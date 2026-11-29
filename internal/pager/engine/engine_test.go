package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func fixture(t *testing.T) Options {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.MkdirAll(source, 0755); err != nil {
		t.Fatal(err)
	}
	return Options{Source: source, Output: filepath.Join(source, "dist", "site"), Site: Site{Title: "Example", BaseURL: "https://example.org/project/"}}
}
func put(t *testing.T, root, p, body string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func mustBuild(t *testing.T, o Options) *Snapshot {
	t.Helper()
	s, err := Build(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPlainSiteDeterministicLinksAndOpaqueBytes(t *testing.T) {
	o := fixture(t)
	put(t, o.Source, "README.md", "# Welcome\n\n[Guide][guide] ![Picture](assets/picture.bin)\n\n[guide]: docs/guide.md#explicit\n")
	put(t, o.Source, "docs/guide.md", "# Guide {#explicit}\n\n[Home](../README.md#welcome) [source](code.txt)\n\n| A | B |\n| --- | --- |\n| x | y |\n\n```go\nprintln(1)\n```\n<a name=\"legacy\"></a> [Legacy](#legacy)\n")
	put(t, o.Source, "docs/code.txt", "source only")
	opaque := string([]byte{0, 255, 1, 13, 10, 128})
	put(t, o.Source, "assets/picture.bin", opaque)
	o.Site.Repository = Repository{URL: "https://code.example/src/main/", Path: "."}
	o.Site.Files = []Mapping{{Path: "README.md", To: "index.html", Render: "markdown"}, {Path: "docs", To: "guide", Render: "markdown"}, {Path: "assets", To: "assets"}}
	// A source-only file requires a separate mapping directory for this case.
	o.Site.Files[1] = Mapping{Path: "docs/guide.md", To: "guide/index.html", Render: "markdown"}
	s := mustBuild(t, o)
	second := mustBuild(t, o)
	if !reflect.DeepEqual(s, second) {
		t.Fatal("build is not deterministic")
	}
	if !bytes.Equal(s.Files["assets/picture.bin"], []byte(opaque)) {
		t.Fatal("opaque bytes changed")
	}
	for _, want := range []string{`/project/guide/index.html#explicit`, `/project/assets/picture.bin`} {
		if !strings.Contains(string(s.Files["index.html"]), want) {
			t.Errorf("missing rewritten %s", want)
		}
	}
	for _, want := range []string{`id="explicit"`, `<table>`, `<code class="language-go">`, `https://code.example/src/main/docs/code.txt`, `/project/index.html#welcome`} {
		if !strings.Contains(string(s.Files["guide/index.html"]), want) {
			t.Errorf("missing %s", want)
		}
	}
	if err := Write(s, o.Output, false); err != nil {
		t.Fatal(err)
	}
	if err := Write(s, o.Output, false); err == nil {
		t.Fatal("overwrite accepted without force")
	}
	if err := Write(s, o.Output, true); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(o.Output, "assets/picture.bin"))
	if !bytes.Equal(got, []byte(opaque)) {
		t.Fatal("write changed binary")
	}
	if strings.Contains(string(s.Files["index.html"]), "__pager") {
		t.Fatal("production contains reload client")
	}
}

func TestSafetyAndFailedValidationPreservesOutput(t *testing.T) {
	o := fixture(t)
	put(t, o.Source, "README.md", "# Home\n")
	o.Site.Files = []Mapping{{Path: "README.md", To: "index.html", Render: "markdown"}}
	s := mustBuild(t, o)
	if err := Write(s, o.Output, false); err != nil {
		t.Fatal(err)
	}
	put(t, o.Source, "README.md", "[missing](absent.md)")
	if _, err := Build(o, nil); err == nil {
		t.Fatal("broken link accepted")
	}
	prior, _ := os.ReadFile(filepath.Join(o.Output, "index.html"))
	if !bytes.Equal(prior, s.Files["index.html"]) {
		t.Fatal("failed validation modified output")
	}
	for _, dest := range []string{"../escape", "/absolute", "a/../../b", "a\\b", "C:/data", ".git/config", "CON.txt", ".pager-output", "__pager/events"} {
		t.Run(dest, func(t *testing.T) {
			test := o
			test.Site.Files = []Mapping{{Path: "README.md", To: dest}}
			if _, err := Build(test, nil); err == nil {
				t.Fatalf("accepted %q", dest)
			}
		})
	}
	for _, dest := range []string{o.Source, filepath.Dir(o.Source), filepath.Join(o.Source, "README.md")} {
		test := o
		test.Output = dest
		if _, err := Build(test, nil); err == nil {
			t.Fatalf("unsafe output accepted: %s", dest)
		}
	}
	test := o
	test.Site.Files = []Mapping{{Path: ".", To: "."}}
	if _, err := Build(test, nil); err == nil {
		t.Fatal("recursive output mapping accepted")
	}
	put(t, o.Source, "unsafe/.git", "gitdir: somewhere")
	if err := CheckDestination(filepath.Join(o.Source, "unsafe"), true); err == nil {
		t.Fatal("checkout replacement accepted")
	}
	put(t, o.Source, "manual/file", "keep")
	if err := CheckDestination(filepath.Join(o.Source, "manual"), true); err == nil {
		t.Fatal("unowned force accepted")
	}
	if err := os.Symlink(filepath.Join(o.Source, "README.md"), filepath.Join(o.Source, "link.md")); err != nil {
		t.Fatal(err)
	}
	test = o
	test.Site.Files = []Mapping{{Path: "link.md", To: "index.html"}}
	if _, err := Build(test, nil); err == nil {
		t.Fatal("source symlink accepted")
	}
	if err := os.Symlink(o.Output, filepath.Join(o.Source, "output-link")); err != nil {
		t.Fatal(err)
	}
	if err := CheckDestination(filepath.Join(o.Source, "output-link"), true); err == nil {
		t.Fatal("output symlink accepted")
	}
	test = o
	test.Output = filepath.Join(o.Source, ".git", "missing-output")
	if err := CheckOptions(&test); err == nil {
		t.Fatal("output inside Git metadata accepted")
	}
}

type testPlugin struct{ part Contribution }

func (p testPlugin) Contribute(Context) (Contribution, error) { return p.part, nil }

func TestPluginLifecycleAndCentralChecks(t *testing.T) {
	o := fixture(t)
	put(t, o.Source, "home.md", "# Home\n")
	o.Site.Files = []Mapping{{Path: "home.md", To: "index.html", Render: "markdown"}}
	var node yaml.Node
	if err := yaml.Unmarshal([]byte("enabled: true"), &node); err != nil {
		t.Fatal(err)
	}
	o.Site.Plugins = map[string]yaml.Node{"test": node}
	for _, doc := range []Document{{Path: "index.html", HTML: "collision"}, {Path: "../escape", HTML: "escape"}, {Path: "generated.html", Markdown: []byte("[bad](missing)")}} {
		registry := Registry{"test": func(yaml.Node) (Plugin, error) { return testPlugin{Contribution{Documents: []Document{doc}}}, nil }}
		if _, err := Build(o, registry); err == nil {
			t.Fatalf("accepted bad plugin document %+v", doc)
		}
	}
	if _, err := Build(o, nil); err == nil {
		t.Fatal("unknown plugin accepted")
	}
}

func TestValidationEscapingTemplatesAndWorktrees(t *testing.T) {
	o := fixture(t)
	put(t, o.Source, ".git", "gitdir: /elsewhere/worktrees/test")
	put(t, o.Source, "index.md", "# Home\n")
	put(t, o.Source, "data.yaml", "valid: [yes]\n")
	put(t, o.Source, "layout.html", `<!doctype html><title>{{.Title}}</title><main>{{.Content}}</main>`)
	o.Site.Title = `<script>alert("x")</script>`
	o.Site.Layout = "layout.html"
	o.Site.Files = []Mapping{{Path: "index.md", To: "index.html", Render: "markdown"}, {Path: "data.yaml", To: "data.yaml", Validate: "yaml"}}
	s := mustBuild(t, o)
	if strings.Contains(string(s.Files["index.html"]), "<script>") {
		t.Fatal("metadata not escaped")
	}
	put(t, o.Source, "data.yaml", "valid: [broken\n")
	if _, err := Build(o, nil); err == nil {
		t.Fatal("invalid YAML accepted")
	}
	put(t, o.Source, "data.yaml", "{\"ok\":true}")
	o.Site.Files[1].Validate = "json"
	mustBuild(t, o)
	put(t, o.Source, "data.yaml", "{\"ok\":}")
	if _, err := Build(o, nil); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	for _, unsafe := range []string{"javascript:alert(1)", "data:text/html,x", "vbscript:hi"} {
		if _, err := SafeURL(unsafe); err == nil {
			t.Errorf("unsafe URL accepted: %s", unsafe)
		}
	}
}

func TestMissingAnchorAndSourceAssets(t *testing.T) {
	o := fixture(t)
	put(t, o.Source, "home.md", "# Home\n\n[x](#missing)")
	o.Site.Files = []Mapping{{Path: "home.md", To: "index.html", Render: "markdown"}}
	if _, err := Build(o, nil); err == nil {
		t.Fatal("missing fragment accepted")
	}
	put(t, o.Source, "home.md", "# Home\n\n<img src=\"a.bin\" alt=\"a\">")
	put(t, o.Source, "a.bin", "bytes")
	if _, err := Build(o, nil); err == nil {
		t.Fatal("unmapped source asset accepted")
	}
	o.Site.Files = append(o.Site.Files, Mapping{Path: "a.bin", To: "assets/a.bin"})
	mustBuild(t, o)
}

func TestEscapedBasePathAndRepositoryURLMapping(t *testing.T) {
	o := fixture(t)
	o.Site.BaseURL = "https://example.org/my%20project/"
	o.Site.Repository = Repository{URL: "https://code.example/src/", Path: "."}
	put(t, o.Source, "home.md", "# Home\n\n[asset](file.txt) [source](https://code.example/src/source.txt)\n")
	put(t, o.Source, "file.txt", "asset")
	put(t, o.Source, "source.txt", "source")
	o.Site.Files = []Mapping{{Path: "home.md", To: "index.html", Render: "markdown"}, {Path: "file.txt", To: "file.txt"}}
	s := mustBuild(t, o)
	if !strings.Contains(string(s.Files["index.html"]), "/my%20project/file.txt") {
		t.Fatal("base path double escaped")
	}
	put(t, o.Source, "home.md", "[source](https://code.example/src/missing.txt)")
	if _, err := Build(o, nil); err == nil {
		t.Fatal("missing mapped repository link accepted")
	}
}

func TestDirectoryNavigationUsesMappedIndex(t *testing.T) {
	o := fixture(t)
	put(t, o.Source, "README.md", "# Home\n\n[Guide](docs/)\n")
	put(t, o.Source, "docs/index.md", "# Guide\n\n[Home](../README.md)\n")
	o.Site.Files = []Mapping{{Path: "README.md", To: "index.html", Render: "markdown"}, {Path: "docs", To: "help", Render: "markdown"}}
	s := mustBuild(t, o)
	if !strings.Contains(string(s.Files["index.html"]), "/project/help/index.html") {
		t.Fatal("directory index not rewritten")
	}
}

func TestWorktreeDirectoryMappingSkipsGitFile(t *testing.T) {
	o := fixture(t)
	o.Output = filepath.Join(filepath.Dir(o.Source), "output")
	put(t, o.Source, ".git", "gitdir: /elsewhere/worktrees/site")
	put(t, o.Source, "index.md", "# Home\n")
	o.Site.Files = []Mapping{{Path: ".", To: ".", Render: "markdown"}}
	s := mustBuild(t, o)
	if len(s.Files) != 1 || s.Files["index.html"] == nil {
		t.Fatal("worktree directory mapping failed")
	}
}
