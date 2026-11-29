package engine

import (
	"bytes"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	blackfriday "github.com/russross/blackfriday/v2"
	"golang.org/x/net/html"
)

const defaultLayout = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · {{.Site.Title}}</title><meta name="description" content="{{.Site.Description}}">
<style>:root{color-scheme:light dark;font-family:system-ui,sans-serif;line-height:1.65}body{margin:0;background:light-dark(#f6f7fb,#151923);color:light-dark(#202535,#e4e8f0)}header,main,footer{max-width:72rem;margin:auto;padding:1.5rem 2rem}header{border-bottom:1px solid #8893a655}main{min-height:65vh}a{color:light-dark(#1759a6,#8cc8ff);text-underline-offset:.2em}a:focus-visible{outline:3px solid #d68b22;outline-offset:3px}h1,h2,h3{line-height:1.25;scroll-margin-top:1rem}pre{overflow:auto;padding:1rem;background:light-dark(#e8edf5,#232b3b);border-radius:.5rem}code{font-size:.9em}table{display:block;overflow:auto;border-collapse:collapse}th,td{padding:.5rem .8rem;border:1px solid #8893a655;text-align:left}img{max-width:100%;height:auto}blockquote{border-left:.25rem solid #8893a6;margin-left:0;padding-left:1rem}nav{display:flex;gap:1rem;flex-wrap:wrap}footer{font-size:.9rem;border-top:1px solid #8893a655}.skip{position:absolute;left:-10000px}.skip:focus{left:1rem}small{overflow-wrap:anywhere}</style></head>
<body><a class="skip" href="#main">Skip to content</a><header><nav aria-label="Site"><a href="{{.BasePath}}">{{.Site.Title}}</a>{{range .Navigation}}<a href="{{.URL}}">{{.Title}}</a>{{end}}</nav></header><main id="main">{{.Content}}</main><footer>{{.Site.Description}}</footer></body></html>`

func BasePath(raw string) (string, error) {
	if raw == "" {
		return "/", nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil || u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" || u.Scheme == "" && u.Host != "" {
		return "", fmt.Errorf("invalid base-url %q", raw)
	}
	if u.Scheme != "" && u.Host == "" {
		return "", fmt.Errorf("base-url requires a host")
	}
	if u.Path != "" && !strings.HasPrefix(u.Path, "/") {
		return "", fmt.Errorf("base-url must be absolute or start with /")
	}
	if strings.Contains(u.Path, "\\") {
		return "", fmt.Errorf("invalid base-url path")
	}
	for _, p := range strings.Split(u.Path, "/") {
		if p == ".." || p == "." {
			return "", fmt.Errorf("unsafe base-url path")
		}
	}
	return strings.TrimSuffix(u.EscapedPath(), "/") + "/", nil
}

// SafeURL validates a browser URL without turning untrusted text into template.URL.
func SafeURL(raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "\\\x00\r\n\t") {
		return nil, fmt.Errorf("unsafe URL %q", raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(u.Scheme) {
	case "", "https", "http", "mailto":
	default:
		return nil, fmt.Errorf("unsafe URL scheme in %q", raw)
	}
	if u.User != nil {
		return nil, fmt.Errorf("credentials in URL are not supported")
	}
	if (u.Scheme == "https" || u.Scheme == "http") && u.Host == "" {
		return nil, fmt.Errorf("URL requires host: %q", raw)
	}
	return u, nil
}

func Template(c Context, filename, fallback string, data any) (template.HTML, error) {
	raw := []byte(fallback)
	if filename != "" {
		var err error
		raw, err = c.Read(Input{Path: filename})
		if err != nil {
			return "", err
		}
	}
	t, err := template.New("page").Parse(string(raw))
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, data); err != nil {
		return "", err
	}
	return template.HTML(b.String()), nil
}

func render(c Context, parts Contribution) (*Snapshot, error) {
	base, err := BasePath(c.Site.BaseURL)
	if err != nil {
		return nil, err
	}
	if c.Site.Repository.URL != "" {
		u, e := SafeURL(c.Site.Repository.URL)
		if e != nil {
			return nil, e
		}
		if u.Host == "" || u.Scheme != "http" && u.Scheme != "https" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("repository.url must be an absolute HTTP(S) directory URL without query or fragment")
		}
		if c.Site.Repository.Path == "" {
			c.Site.Repository.Path = "."
		}
		if _, e := c.Resolve(Input{Path: c.Site.Repository.Path}); e != nil {
			return nil, e
		}
	}
	s := &Snapshot{Files: map[string][]byte{}, BasePath: base, Diagnostics: parts.Diagnostics}
	occupied := map[string]bool{}
	sources := map[string]string{}
	reserve := func(dest string, in Input) error {
		if err := Relative(dest, false); err != nil {
			return err
		}
		if path.Clean(dest) != dest {
			return fmt.Errorf("destination must be clean: %s", dest)
		}
		if strings.EqualFold(strings.SplitN(dest, "/", 2)[0], "__pager") {
			return fmt.Errorf("destination uses reserved preview namespace: %s", dest)
		}
		key := strings.ToLower(dest)
		if occupied[key] {
			return fmt.Errorf("destination collision: %s", dest)
		}
		for p := range occupied {
			if strings.HasPrefix(p, key+"/") || strings.HasPrefix(key, p+"/") {
				return fmt.Errorf("file/directory collision: %s and %s", dest, p)
			}
		}
		occupied[key] = true
		if in.Path != "" {
			p, e := c.Resolve(in)
			if e != nil {
				return e
			}
			if _, exists := sources[p]; exists {
				return fmt.Errorf("input mapped more than once: %s", p)
			}
			sources[p] = dest
		}
		return nil
	}
	for _, a := range parts.Assets {
		if err := reserve(a.Path, a.Source); err != nil {
			return nil, err
		}
		s.Files[a.Path] = a.Bytes
	}
	for _, d := range parts.Documents {
		if err := reserve(d.Path, d.Source); err != nil {
			return nil, err
		}
		s.Files[d.Path] = nil
	}
	for _, d := range parts.Documents {
		body := d.HTML
		if d.Markdown != nil {
			// Blackfriday parses inline/reference links and images into an AST;
			// HTML parsing below handles these and authored inline HTML uniformly.
			body = template.HTML(blackfriday.Run(d.Markdown, blackfriday.WithExtensions(blackfriday.CommonExtensions|blackfriday.AutoHeadingIDs|blackfriday.HeadingIDs)))
		}
		body, err = rewrite(c, d, string(body), base, sources, s.Files)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.Path, err)
		}
		title := d.Title
		if title == "" {
			title = c.Site.Title
		}
		layout := d.Layout
		if layout == "" {
			layout = c.Site.Layout
		}
		page, err := Template(c, layout, defaultLayout, Page{Site: c.Site, Title: title, Path: d.Path, BasePath: base, Content: d.Before + body + d.After, Data: parts.Data, Navigation: parts.Navigation})
		if err != nil {
			return nil, fmt.Errorf("%s layout: %w", d.Path, err)
		}
		s.Files[d.Path] = []byte(page)
	}
	// Validate links after all pages exist, including template/plugin additions.
	if err := checkLinks(c, s, parts.Documents); err != nil {
		return nil, err
	}
	return s, nil
}

func visit(n *html.Node, fn func(*html.Node) error) error {
	if err := fn(n); err != nil {
		return err
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if err := visit(ch, fn); err != nil {
			return err
		}
	}
	return nil
}

func rewrite(c Context, d Document, raw, base string, sources map[string]string, files map[string][]byte) (template.HTML, error) {
	tree, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return "", err
	}
	err = visit(tree, func(n *html.Node) error {
		for i, a := range n.Attr {
			if a.Key != "href" && a.Key != "src" {
				continue
			}
			u, err := SafeURL(a.Val)
			if err != nil {
				return err
			}
			if u.IsAbs() || u.Host != "" || u.Path == "" || strings.HasPrefix(u.Path, "/") {
				continue
			}
			var dest string
			if d.Source.Path != "" {
				in := Input{From: d.Source.From, Path: path.Clean(path.Join(path.Dir(d.Source.Path), u.Path))}
				p, err := c.Resolve(in)
				if err != nil {
					return err
				}
				if mapped, ok := sources[p]; ok {
					dest = mapped
				} else if info, e := os.Stat(p); e == nil {
					if info.IsDir() {
						for _, index := range []string{"index.md", "README.md", "index.html"} {
							if mapped, ok := sources[filepath.Join(p, index)]; ok {
								dest = mapped
								break
							}
						}
						if dest == "" {
							candidate := path.Clean(path.Join(path.Dir(d.Path), u.Path))
							if _, ok := lookup(files, candidate); ok {
								dest = candidate
							}
						}
					}
					if dest == "" {
						if c.Site.Repository.URL == "" {
							return fmt.Errorf("link %q exists in source but is not mapped; configure repository.url or map it", a.Val)
						}
						root, e := c.Resolve(Input{Path: c.Site.Repository.Path})
						if e != nil {
							return e
						}
						if !Within(root, p) {
							return fmt.Errorf("link outside repository.path: %s", a.Val)
						}
						rel, _ := filepath.Rel(root, p)
						ru, _ := url.Parse(strings.TrimSuffix(c.Site.Repository.URL, "/") + "/")
						target := &url.URL{Path: filepath.ToSlash(rel), RawQuery: u.RawQuery, Fragment: u.Fragment}
						if info.IsDir() {
							target.Path += "/"
						}
						n.Attr[i].Val = ru.ResolveReference(target).String()
						continue
					}
				} else if !os.IsNotExist(e) {
					return e
				}
			}
			if dest == "" {
				dest = path.Clean(path.Join(path.Dir(d.Path), u.Path))
				if _, ok := lookup(files, dest); !ok {
					return fmt.Errorf("unresolved local link %q", a.Val)
				}
			}
			decodedBase, _ := url.PathUnescape(base)
			u.Path = decodedBase + dest
			u.RawPath = ""
			n.Attr[i].Val = u.String()
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	err = visit(tree, func(n *html.Node) error {
		if n.Type == html.ElementNode && n.Data == "body" {
			for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
				if err := html.Render(&b, ch); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return template.HTML(b.String()), err
}

func lookup(files map[string][]byte, p string) (string, bool) {
	clean := path.Clean(p)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	if _, ok := files[p]; ok {
		return p, true
	}
	for _, candidate := range []string{path.Join(p, "index.html"), p + ".html"} {
		if _, ok := files[candidate]; ok {
			return candidate, true
		}
	}
	return "", false
}

func checkLinks(c Context, s *Snapshot, docs []Document) error {
	anchors := map[string]map[string]bool{}
	for _, p := range s.Paths() {
		if strings.EqualFold(path.Ext(p), ".html") {
			tree, e := html.Parse(bytes.NewReader(s.Files[p]))
			if e != nil {
				return e
			}
			anchors[p] = map[string]bool{}
			_ = visit(tree, func(n *html.Node) error {
				for _, a := range n.Attr {
					if a.Key == "id" || n.Data == "a" && a.Key == "name" {
						anchors[p][a.Val] = true
					}
				}
				return nil
			})
		}
	}
	base, _ := url.PathUnescape(s.BasePath)
	for _, d := range docs {
		tree, err := html.Parse(bytes.NewReader(s.Files[d.Path]))
		if err != nil {
			return err
		}
		err = visit(tree, func(n *html.Node) error {
			for _, a := range n.Attr {
				if a.Key != "href" && a.Key != "src" {
					continue
				}
				u, e := SafeURL(a.Val)
				if e != nil {
					return e
				}
				if u.IsAbs() || u.Host != "" {
					if err := checkRepositoryLink(c, u); err != nil {
						return err
					}
					continue
				}
				p := d.Path
				if u.Path != "" {
					if strings.HasPrefix(u.Path, "/") {
						if !strings.HasPrefix(u.Path, base) {
							return fmt.Errorf("local URL outside base path: %s", a.Val)
						}
						p = strings.TrimPrefix(u.Path, base)
					} else {
						p = path.Join(path.Dir(d.Path), u.Path)
					}
				}
				target, ok := lookup(s.Files, p)
				if !ok {
					return fmt.Errorf("missing local target %q", a.Val)
				}
				if u.Fragment != "" && anchors[target] != nil && !anchors[target][u.Fragment] {
					return fmt.Errorf("missing anchor %q in %s", u.Fragment, target)
				}
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("%s: %w", d.Path, err)
		}
	}
	return nil
}

func checkRepositoryLink(c Context, u *url.URL) error {
	if c.Site.Repository.URL == "" {
		return nil
	}
	repo, err := url.Parse(c.Site.Repository.URL)
	if err != nil {
		return err
	}
	prefix := strings.TrimSuffix(repo.Path, "/") + "/"
	if u.Scheme != repo.Scheme || u.Host != repo.Host || !strings.HasPrefix(u.Path, prefix) {
		return nil
	}
	rel := strings.TrimPrefix(u.Path, prefix)
	if rel == "" {
		rel = "."
	}
	if err := Relative(rel, true); err != nil {
		return err
	}
	p, err := c.Resolve(Input{Path: path.Join(c.Site.Repository.Path, rel)})
	if err != nil {
		return err
	}
	if _, err := os.Stat(p); err != nil {
		return fmt.Errorf("source-repository link %s: %w", u.String(), err)
	}
	return nil
}
