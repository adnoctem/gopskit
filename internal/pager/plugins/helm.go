package plugins

import (
	"encoding/hex"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/adnoctem/gopskit/internal/pager/engine"
	"gopkg.in/yaml.v3"
)

type helmConfig struct {
	Enabled       bool         `yaml:"enabled"`
	Index         engine.Input `yaml:"index"`
	RepositoryURL string       `yaml:"repository-url"`
	ChartsDir     string       `yaml:"charts-dir"`
	Readme        string       `yaml:"readme"`
	Browse        struct {
		Enabled         bool   `yaml:"enabled"`
		Path            string `yaml:"path"`
		Layout          string `yaml:"layout"`
		Catalog         string `yaml:"catalog"`
		CatalogTemplate string `yaml:"catalog-template"`
		MissingReadme   string `yaml:"missing-readme"`
	} `yaml:"browse"`
	Downloads struct {
		Enabled   bool   `yaml:"enabled"`
		Title     string `yaml:"title"`
		Versions  int    `yaml:"versions"`
		Selection string `yaml:"selection"`
		Template  string `yaml:"template"`
	} `yaml:"downloads"`
}

type helmPlugin struct{ config helmConfig }

func newHelm(n yaml.Node) (engine.Plugin, error) {
	c := helmConfig{ChartsDir: "charts", Readme: "README.md"}
	c.Browse.Path = "."
	c.Browse.Catalog = "charts/index.html"
	c.Browse.MissingReadme = "fallback"
	c.Downloads.Title = "Published downloads"
	c.Downloads.Selection = "all"
	if err := engine.Decode(n, &c); err != nil {
		return nil, err
	}
	return helmPlugin{c}, nil
}

// Index fields are deliberately independent from core. Unknown upstream Helm
// metadata is allowed; typed fields used by pager are validated, never marshaled.
type release struct {
	APIVersion string   `yaml:"apiVersion"`
	Name       string   `yaml:"name"`
	Version    string   `yaml:"version"`
	AppVersion string   `yaml:"appVersion"`
	Digest     string   `yaml:"digest"`
	URLs       []string `yaml:"urls"`
	semantic   *semver.Version
}
type chartIndex struct {
	APIVersion string               `yaml:"apiVersion"`
	Entries    map[string][]release `yaml:"entries"`
}

type Chart struct {
	Name, URL, SourceVersion string
	Published                bool
	Releases                 []release
}
type Catalog struct{ Charts []Chart }
type downloadData struct {
	Title    string
	Chart    Chart
	Releases []release
}

func chartName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for _, ch := range name {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9', ch == '-', ch == '_', ch == '.':
		default:
			return false
		}
	}
	return engine.Relative(name, false) == nil
}

func loadIndex(c engine.Context, cfg helmConfig) (chartIndex, error) {
	var index chartIndex
	raw, err := c.Read(cfg.Index)
	if err != nil {
		return index, err
	}
	if err := engine.YAML(raw, &index); err != nil {
		return index, err
	}
	if index.APIVersion != "v1" || index.Entries == nil {
		return index, fmt.Errorf("expected Helm v1 index with entries mapping")
	}
	var repository *url.URL
	if cfg.RepositoryURL != "" {
		repository, err = engine.SafeURL(cfg.RepositoryURL)
		if err != nil {
			return index, err
		}
		if repository.Host == "" || repository.Scheme == "" || repository.RawQuery != "" || repository.Fragment != "" {
			return index, fmt.Errorf("repository-url must be an absolute HTTP(S) directory URL")
		}
		repository.Path = strings.TrimSuffix(repository.Path, "/") + "/"
	}
	for _, name := range keys(index.Entries) {
		versions := index.Entries[name]
		if !chartName(name) || len(versions) == 0 {
			return index, fmt.Errorf("invalid chart entry %q", name)
		}
		seen := map[string]bool{}
		for i := range versions {
			v := &versions[i]
			if v.Name != name || v.APIVersion != "v1" && v.APIVersion != "v2" {
				return index, fmt.Errorf("chart %s: inconsistent name or invalid chart apiVersion", name)
			}
			v.semantic, err = semver.NewVersion(v.Version)
			if err != nil {
				return index, fmt.Errorf("chart %s version %q: %w", name, v.Version, err)
			}
			canonical := v.semantic.String()
			if seen[canonical] {
				return index, fmt.Errorf("duplicate chart version: %s %s", name, v.Version)
			}
			seen[canonical] = true
			digest, e := hex.DecodeString(v.Digest)
			if e != nil || len(digest) != 32 {
				return index, fmt.Errorf("chart %s %s: expected SHA256 digest", name, v.Version)
			}
			if len(v.URLs) == 0 {
				return index, fmt.Errorf("chart %s %s: missing download URLs", name, v.Version)
			}
			for j, raw := range v.URLs {
				u, e := engine.SafeURL(raw)
				if e != nil {
					return index, e
				}
				if raw == "" || u.Scheme == "mailto" || u.Fragment != "" {
					return index, fmt.Errorf("invalid download URL %q", raw)
				}
				if !u.IsAbs() {
					if repository == nil {
						return index, fmt.Errorf("relative download URL %q requires repository-url", raw)
					}
					u = repository.ResolveReference(u)
				}
				v.URLs[j] = u.String()
			}
		}
		sort.Slice(versions, func(i, j int) bool {
			n := versions[i].semantic.Compare(versions[j].semantic)
			if n == 0 {
				return versions[i].Version > versions[j].Version
			}
			return n > 0
		})
		index.Entries[name] = versions
	}
	return index, nil
}

func keys[V any](m map[string]V) []string {
	k := make([]string, 0, len(m))
	for key := range m {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}

type sourceChart struct {
	Version string
	Readme  engine.Input
	Bytes   []byte
}

func sourceCharts(c engine.Context, cfg helmConfig) (map[string]sourceChart, error) {
	out := map[string]sourceChart{}
	root, err := c.Resolve(engine.Input{Path: cfg.ChartsDir})
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := engine.Relative(cfg.Readme, false); err != nil {
		return nil, err
	}
	for _, dir := range entries {
		if strings.EqualFold(dir.Name(), ".git") || engine.Within(c.Output, filepath.Join(root, dir.Name())) {
			continue
		}
		if !dir.IsDir() && dir.Type()&os.ModeSymlink == 0 {
			continue
		}
		p := path.Join(cfg.ChartsDir, dir.Name())
		if _, err := c.Resolve(engine.Input{Path: p}); err != nil {
			return nil, err
		}
		if !dir.IsDir() {
			continue
		}
		raw, err := c.Read(engine.Input{Path: path.Join(p, "Chart.yaml")})
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var meta struct {
			Name       string `yaml:"name"`
			Version    string `yaml:"version"`
			APIVersion string `yaml:"apiVersion"`
		}
		if err := engine.YAML(raw, &meta); err != nil {
			return nil, err
		}
		if !chartName(meta.Name) || meta.APIVersion != "v1" && meta.APIVersion != "v2" {
			return nil, fmt.Errorf("invalid Chart.yaml identity in %s", p)
		}
		if _, err := semver.NewVersion(meta.Version); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if _, exists := out[meta.Name]; exists {
			return nil, fmt.Errorf("duplicate source chart identity %s", meta.Name)
		}
		in := engine.Input{Path: path.Join(p, cfg.Readme)}
		b, err := c.Read(in)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		out[meta.Name] = sourceChart{Version: meta.Version, Readme: in, Bytes: b}
	}
	return out, nil
}

func selected(all []release, cfg helmConfig) []release {
	var out []release
	for _, r := range all {
		if cfg.Downloads.Selection == "stable" && r.semantic.Prerelease() != "" {
			continue
		}
		out = append(out, r)
	}
	if cfg.Downloads.Selection == "latest" && len(out) > 0 {
		for _, r := range out {
			if r.semantic.Prerelease() == "" {
				return []release{r}
			}
		}
		return out[:1]
	}
	if cfg.Downloads.Versions > 0 && len(out) > cfg.Downloads.Versions {
		out = out[:cfg.Downloads.Versions]
	}
	return out
}

const catalogTemplate = `<h1>Browse charts</h1><p>Source documentation describes the current checkout. Published packages may differ.</p><ul>{{range .Charts}}<li><a href="{{.URL}}">{{.Name}}</a>{{if .SourceVersion}} — source {{.SourceVersion}}{{end}}{{if not .Published}} (unpublished){{end}}</li>{{end}}</ul>`
const downloadsTemplate = `<section aria-labelledby="published-downloads"><h2 id="published-downloads">{{.Title}}</h2>{{if .Releases}}<p>These are published packages; the source documentation above may describe a different version. Download links may open in your browser.</p><ul>{{range .Releases}}<li><strong>Chart {{.Version}}</strong>{{if .AppVersion}} · app {{.AppVersion}}{{end}}<ul>{{range .URLs}}<li><a href="{{.}}" download>Download chart package</a></li>{{end}}</ul><small>SHA256: <code>{{.Digest}}</code></small></li>{{end}}</ul>{{else}}<p>No published packages match this selection.</p>{{end}}</section>`
const sourceLabel = `<aside aria-label="Documentation version"><p>{{if .SourceVersion}}Current source documentation: chart {{.SourceVersion}}.{{else}}No local README is available for this historical chart.{{end}} {{if not .Published}}This chart is unpublished.{{else}}Published packages may differ from the current source documentation.{{end}}</p></aside>`

func (p helmPlugin) Contribute(c engine.Context) (engine.Contribution, error) {
	out := engine.Contribution{}
	cfg := p.config
	if !cfg.Enabled {
		return out, nil
	}
	if cfg.Downloads.Versions < 0 {
		return out, fmt.Errorf("downloads.versions cannot be negative")
	}
	if cfg.Downloads.Selection != "all" && cfg.Downloads.Selection != "stable" && cfg.Downloads.Selection != "latest" {
		return out, fmt.Errorf("downloads.selection must be all, stable or latest")
	}
	if cfg.Browse.MissingReadme != "fallback" && cfg.Browse.MissingReadme != "omit" {
		return out, fmt.Errorf("browse.missing-readme must be fallback or omit")
	}
	index, err := loadIndex(c, cfg)
	if err != nil {
		return out, err
	}
	if !cfg.Browse.Enabled {
		return out, nil
	}
	if err := engine.Relative(cfg.Browse.Path, true); err != nil {
		return out, err
	}
	if err := engine.Relative(cfg.Browse.Catalog, false); err != nil {
		return out, err
	}
	base, err := engine.BasePath(c.Site.BaseURL)
	if err != nil {
		return out, err
	}
	sources, err := sourceCharts(c, cfg)
	if err != nil {
		return out, err
	}
	names := map[string]bool{}
	for name := range sources {
		names[name] = true
	}
	for name := range index.Entries {
		names[name] = true
	}
	catalog := Catalog{}
	for _, name := range keys(names) {
		source := sources[name]
		if source.Bytes == nil {
			out.Diagnostics = append(out.Diagnostics, fmt.Sprintf("helm: %s has no local README (%s)", name, cfg.Browse.MissingReadme))
			if cfg.Browse.MissingReadme == "omit" {
				continue
			}
		}
		dest := path.Join(cfg.Browse.Path, name, "index.html")
		chart := Chart{Name: name, URL: base + strings.TrimSuffix(dest, "index.html"), SourceVersion: source.Version, Published: len(index.Entries[name]) > 0, Releases: index.Entries[name]}
		catalog.Charts = append(catalog.Charts, chart)
		before, err := engine.Template(c, "", sourceLabel, chart)
		if err != nil {
			return out, err
		}
		doc := engine.Document{Path: dest, Title: name, Layout: cfg.Browse.Layout, Markdown: source.Bytes, Before: before}
		if source.Bytes != nil {
			doc.Source = source.Readme
		} else {
			doc.HTML = template.HTML("<h1>" + template.HTMLEscapeString(name) + "</h1>")
		}
		if cfg.Downloads.Enabled {
			doc.After, err = engine.Template(c, cfg.Downloads.Template, downloadsTemplate, downloadData{Title: cfg.Downloads.Title, Chart: chart, Releases: selected(index.Entries[name], cfg)})
			if err != nil {
				return out, err
			}
		}
		out.Documents = append(out.Documents, doc)
	}
	body, err := engine.Template(c, cfg.Browse.CatalogTemplate, catalogTemplate, catalog)
	if err != nil {
		return out, err
	}
	out.Documents = append(out.Documents, engine.Document{Path: cfg.Browse.Catalog, Title: "Browse charts", Layout: cfg.Browse.Layout, HTML: body})
	out.Data = map[string]any{"helm": catalog}
	out.Navigation = []engine.Navigation{{Title: "Browse charts", URL: base + cfg.Browse.Catalog}}
	return out, nil
}
