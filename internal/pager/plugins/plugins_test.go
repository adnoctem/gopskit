package plugins

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adnoctem/gopskit/internal/pager/engine"
	"gopkg.in/yaml.v3"
)

func write(t *testing.T, root, p, body string) {
	t.Helper()
	file := filepath.Join(root, p)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func options(t *testing.T) engine.Options {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "source")
	published := filepath.Join(source, "dist", "published")
	if err := os.MkdirAll(published, 0755); err != nil {
		t.Fatal(err)
	}
	write(t, source, "README.md", "# Home\n")
	return engine.Options{Source: source, Published: published, Output: filepath.Join(source, "dist", "pages"), Site: engine.Site{Title: "Example", BaseURL: "/project/", Files: []engine.Mapping{{Path: "README.md", To: "index.html", Render: "markdown"}}, Plugins: map[string]yaml.Node{}}}
}
func configure(t *testing.T, o *engine.Options, name, config string) {
	t.Helper()
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(config), &n); err != nil {
		t.Fatal(err)
	}
	o.Site.Plugins[name] = n
}

const helmSettings = `enabled: true
index: {from: published, path: index.yaml}
repository-url: https://packages.example/repo/
browse: {enabled: true, path: ., catalog: catalog/index.html, missing-readme: fallback}
downloads: {enabled: true, title: Packages, versions: 0, selection: all}
`

func index(versions ...string) string {
	s := "# preserve this comment and spelling\napiVersion: v1\nentries:\n  demo:\n"
	for _, v := range versions {
		s += fmt.Sprintf("    - apiVersion: v2\n      name: demo\n      version: %q\n      appVersion: app-%s\n      digest: %s\n      urls: [\"demo-%s.tgz\", \"https://cdn.example/%s.tgz\"]\n", v, v, strings.Repeat("a", 64), v, v)
	}
	return s
}

func TestHelmSortingBrowseDownloadsAndOpaqueIndex(t *testing.T) {
	o := options(t)
	raw := index("1.9.0", "1.10.0", "2.0.0-rc.1")
	write(t, o.Published, "index.yaml", raw)
	// Identity comes from Chart.yaml, not its filesystem directory name.
	write(t, o.Source, "charts/unrelated/Chart.yaml", "apiVersion: v2\nname: demo\nversion: 3.0.0\n")
	write(t, o.Source, "charts/unrelated/README.md", "# Demo\n\n| Setting | Default |\n| --- | --- |\n| on | true |\n")
	configure(t, &o, "helm", helmSettings)
	o.Site.Files = append(o.Site.Files, engine.Mapping{From: "published", Path: "index.yaml", To: "index.yaml"})
	s, err := engine.Build(o, Registry())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(s.Files["index.yaml"], []byte(raw)) {
		t.Fatal("index bytes changed")
	}
	page := string(s.Files["demo/index.html"])
	for _, want := range []string{"chart 3.0.0", "app-1.10.0", "https://packages.example/repo/demo-1.10.0.tgz", "https://cdn.example/1.10.0.tgz", "SHA256", "<table>"} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Index(page, "Chart 2.0.0-rc.1") > strings.Index(page, "Chart 1.10.0") || strings.Index(page, "Chart 1.10.0") > strings.Index(page, "Chart 1.9.0") {
		t.Fatal("versions not semantically sorted")
	}
	if !strings.Contains(string(s.Files["catalog/index.html"]), "/project/demo/") {
		t.Fatal("catalog missing chart URL")
	}
	if !strings.Contains(string(s.Files["index.html"]), "/project/catalog/index.html") {
		t.Fatal("landing lacks browse navigation")
	}
	for _, selection := range []string{"latest", "stable"} {
		test := o
		test.Site.Plugins = map[string]yaml.Node{}
		configure(t, &test, "helm", strings.Replace(helmSettings, "selection: all", "selection: "+selection, 1))
		got, err := engine.Build(test, Registry())
		if err != nil {
			t.Fatal(err)
		}
		page := string(got.Files["demo/index.html"])
		if strings.Contains(page, "Chart 2.0.0-rc.1") {
			t.Fatalf("%s included prerelease", selection)
		}
		if selection == "latest" && strings.Contains(page, "Chart 1.9.0") {
			t.Fatal("latest included history")
		}
	}
}

func TestHelmSwitchesFallbackAndSourceOnly(t *testing.T) {
	o := options(t)
	write(t, o.Published, "index.yaml", index("1.0.0"))
	configure(t, &o, "helm", helmSettings)
	s, err := engine.Build(o, Registry())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(s.Files["demo/index.html"]), "historical chart") {
		t.Fatal("missing fallback")
	}
	if len(s.Diagnostics) != 1 {
		t.Fatal("missing fallback diagnostic")
	}
	configure(t, &o, "helm", strings.Replace(helmSettings, "missing-readme: fallback", "missing-readme: omit", 1))
	s, err = engine.Build(o, Registry())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Files["demo/index.html"]; ok {
		t.Fatal("omitted chart generated")
	}
	write(t, o.Source, "charts/new/Chart.yaml", "apiVersion: v2\nname: fresh\nversion: 0.1.0\n")
	write(t, o.Source, "charts/new/README.md", "# Fresh\n")
	configure(t, &o, "helm", strings.Replace(helmSettings, "downloads: {enabled: true", "downloads: {enabled: false", 1))
	s, err = engine.Build(o, Registry())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(s.Files["demo/index.html"]), "Download chart package") {
		t.Fatal("disabled downloads rendered")
	}
	if !strings.Contains(string(s.Files["fresh/index.html"]), "unpublished") {
		t.Fatal("source only chart not labeled")
	}
	configure(t, &o, "helm", strings.Replace(helmSettings, "browse: {enabled: true", "browse: {enabled: false", 1))
	s, err = engine.Build(o, Registry())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Files) != 1 {
		t.Fatal("browse disabled but pages generated")
	}
}

func TestHelmMalformedInputsAndCollisions(t *testing.T) {
	for name, raw := range map[string]string{"version": index("bogus"), "duplicate": index("1.0.0", "1.0.0"), "name": strings.Replace(index("1.0.0"), "name: demo", "name: other", 1), "digest": strings.Replace(index("1.0.0"), strings.Repeat("a", 64), "bad", 1), "unsafe": strings.ReplaceAll(index("1.0.0"), "demo-1.0.0.tgz", "javascript:alert(1)"), "api": strings.Replace(index("1.0.0"), "apiVersion: v1", "apiVersion: v0", 1)} {
		t.Run(name, func(t *testing.T) {
			o := options(t)
			write(t, o.Published, "index.yaml", raw)
			configure(t, &o, "helm", helmSettings)
			if _, err := engine.Build(o, Registry()); err == nil {
				t.Fatal("bad index accepted")
			}
		})
	}
	o := options(t)
	write(t, o.Published, "index.yaml", index("1.0.0"))
	configure(t, &o, "helm", strings.Replace(helmSettings, "catalog/index.html", "index.html", 1))
	if _, err := engine.Build(o, Registry()); err == nil {
		t.Fatal("manual/plugin collision accepted")
	}
}

func TestDisabledPluginsAndStrictSettings(t *testing.T) {
	o := options(t)
	o.Published = filepath.Join(o.Source, "missing")
	configure(t, &o, "helm", "enabled: false\nindex: {path: absent.yaml}\n")
	configure(t, &o, "artifacthub", "enabled: false\nmetadata: {path: absent.yaml}\n")
	if _, err := engine.Build(o, Registry()); err != nil {
		t.Fatal(err)
	}
	configure(t, &o, "helm", "enabled: false\nunknown-field: true\n")
	if _, err := engine.Build(o, Registry()); err == nil {
		t.Fatal("disabled plugin unknown field accepted")
	}
}

func TestArtifactHubIdentityAndPreservation(t *testing.T) {
	o := options(t)
	raw := "# identity must stay byte exact\nrepositoryID: 7b2a14c5-7c34-4cb3-8a60-1c909e5ba82b\nowners:\n  - name: Example\n    email: example@example.org\n"
	write(t, o.Source, "metadata.yml", raw)
	settings := "enabled: true\nmetadata: {path: metadata.yml}\nbaseline: {from: published, path: artifacthub-repo.yml}\nbootstrap: false\n"
	configure(t, &o, "artifacthub", settings)
	if _, err := engine.Build(o, Registry()); err == nil {
		t.Fatal("missing baseline accepted without bootstrap")
	}
	configure(t, &o, "artifacthub", strings.Replace(settings, "bootstrap: false", "bootstrap: true", 1))
	s, err := engine.Build(o, Registry())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(s.Files["artifacthub-repo.yml"], []byte(raw)) {
		t.Fatal("metadata bytes changed")
	}
	write(t, o.Published, "artifacthub-repo.yml", raw)
	configure(t, &o, "artifacthub", settings)
	if _, err := engine.Build(o, Registry()); err != nil {
		t.Fatal(err)
	}
	write(t, o.Published, "artifacthub-repo.yml", strings.Replace(raw, "7b2a14c5", "8b2a14c5", 1))
	if _, err := engine.Build(o, Registry()); err == nil {
		t.Fatal("identity mismatch accepted")
	}
	write(t, o.Source, "metadata.yml", "repositoryID: not-a-uuid")
	if _, err := engine.Build(o, Registry()); err == nil {
		t.Fatal("invalid identity accepted")
	}
}

func TestPluginTemplates(t *testing.T) {
	o := options(t)
	write(t, o.Published, "index.yaml", index("1.0.0"))
	write(t, o.Source, "downloads.html", `<h2>{{.Title}}</h2>{{range .Releases}}<a href="{{index .URLs 0}}">Custom {{.Version}}</a>{{end}}`)
	write(t, o.Source, "catalog.html", `<h1>Custom catalog</h1>{{range .Charts}}<a href="{{.URL}}">{{.Name}}</a>{{end}}`)
	settings := strings.Replace(helmSettings, "selection: all", "selection: all, template: downloads.html", 1)
	settings = strings.Replace(settings, "missing-readme: fallback", "missing-readme: fallback, catalog-template: catalog.html", 1)
	configure(t, &o, "helm", settings)
	s, err := engine.Build(o, Registry())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(s.Files["demo/index.html"]), "Custom 1.0.0") || !strings.Contains(string(s.Files["catalog/index.html"]), "Custom catalog") {
		t.Fatal("custom templates not applied")
	}
}

// The vendored fixtures are unchanged README/Chart.yaml pairs from the sibling
// charts checkout. Discover identities from Chart.yaml just as the plugin does.
func TestRealChartReadmes(t *testing.T) {
	o := options(t)
	// Bazel runfiles are symlinks; materialize regular fixture inputs so the
	// engine's production symlink policy is also exercised under Bazel.
	fixtureRoot := "testdata"
	charts, err := os.ReadDir(filepath.Join(fixtureRoot, "charts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range charts {
		for _, name := range []string{"README.md", "Chart.yaml"} {
			p := filepath.Join("charts", dir.Name(), name)
			b, err := os.ReadFile(filepath.Join(fixtureRoot, p))
			if err != nil {
				t.Fatal(err)
			}
			write(t, o.Source, p, string(b))
		}
	}
	o.Site.Files = []engine.Mapping{{Path: "README.md", To: "index.html", Render: "markdown"}}
	write(t, o.Published, "index.yaml", "apiVersion: v1\nentries: {}\n")
	configure(t, &o, "helm", helmSettings)
	s, err := engine.Build(o, Registry())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range charts {
		raw, err := os.ReadFile(filepath.Join(fixtureRoot, "charts", dir.Name(), "Chart.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		var meta struct {
			Name string `yaml:"name"`
		}
		if err := yaml.Unmarshal(raw, &meta); err != nil {
			t.Fatal(err)
		}
		page := string(s.Files[meta.Name+"/index.html"])
		if !strings.Contains(page, "<table>") || !strings.Contains(page, "<img") || !strings.Contains(page, "unpublished") {
			t.Errorf("real README not rendered for %s", meta.Name)
		}
	}
}

func TestChartInputRootCanBeWorktreeRoot(t *testing.T) {
	o := options(t)
	write(t, o.Source, ".git", "gitdir: /elsewhere/worktrees/site")
	write(t, o.Published, "index.yaml", index("1.0.0"))
	write(t, o.Source, "package/Chart.yaml", "apiVersion: v2\nname: demo\nversion: 1.0.0\n")
	write(t, o.Source, "package/README.md", "# Demo\n")
	o.Output = filepath.Join(o.Source, "site")
	write(t, o.Output, "ignored", "previous output")
	configure(t, &o, "helm", helmSettings+"charts-dir: .\n")
	if _, err := engine.Build(o, Registry()); err != nil {
		t.Fatal(err)
	}
}
