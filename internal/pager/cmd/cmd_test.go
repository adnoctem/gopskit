package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adnoctem/gopskit/internal/pager/app"
	"github.com/spf13/pflag"
)

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	a, err := app.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Log.Sync() }()
	root := NewRootCommand(a)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), err
}

func TestConfigPathsCLIProvenanceAndDryRun(t *testing.T) {
	root := t.TempDir()
	configDir := filepath.Join(root, "project", "config")
	cwd := filepath.Join(root, "elsewhere")
	if err := os.MkdirAll(cwd, 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	write(t, filepath.Join(root, "project", "site", "index.md"), "# Configured\n")
	file := filepath.Join(configDir, "pager.yaml")
	write(t, file, "source-dir: ../site\noutput-dir: ../dist/pages\nsite:\n  title: Test\n  files:\n    - {path: index.md, to: index.html, render: markdown}\n")
	if _, err := execute(t, "validate", "--config", file); err != nil {
		t.Fatal(err)
	}
	out, err := execute(t, "build", "--config", file, "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "write index.html") || !strings.Contains(out, "sha256:") {
		t.Fatal("missing deterministic plan")
	}
	if _, err := os.Stat(filepath.Join(root, "project", "dist")); !os.IsNotExist(err) {
		t.Fatal("validate/dry-run wrote destination")
	}
	write(t, filepath.Join(cwd, "override", "index.md"), "# CLI\n")
	if _, err := execute(t, "build", "--config", file, "--source-dir", "override", "--output-dir", "result"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(cwd, "result", "index.html"))
	if err != nil || !strings.Contains(string(b), "CLI") {
		t.Fatalf("CLI path precedence failed: %s %v", b, err)
	}
	if _, err := execute(t, "build", "--config", file, "--source-dir", "override", "--output-dir", "result"); err == nil {
		t.Fatal("existing output accepted")
	}
	if _, err := execute(t, "build", "--config", file, "--source-dir", "override", "--output-dir", "result", "-f"); err != nil {
		t.Fatal(err)
	}
}

func TestStrictConfigAndSearch(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	write(t, filepath.Join(root, "home.md"), "# Home\n")
	valid := "source-dir: .\noutput-dir: dist/pages\nsite:\n  title: Example\n  files: [{path: home.md, to: index.html, render: markdown}]\n"
	write(t, filepath.Join(root, "pager.yaml"), valid)
	if _, err := execute(t, "validate"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{valid + "unknown-root: true\n", strings.Replace(valid, "title:", "titlle:", 1), strings.Replace(valid, "render: markdown", "render: markdown, typo: true", 1), valid + "  plugins: {helm: {enabled: false, typo: true}}\n", valid + "  plugins: {unknown: {enabled: false}}\n"} {
		write(t, filepath.Join(root, "pager.yaml"), bad)
		if _, err := execute(t, "validate"); err == nil {
			t.Fatalf("unknown settings accepted: %s", bad)
		}
	}
}

func TestHelpVersionAndNoKubernetesFlags(t *testing.T) {
	out, err := execute(t, "--version")
	if err != nil || !strings.HasPrefix(out, "GOpsKit pager ") {
		t.Fatalf("version identity: %q %v", out, err)
	}
	out, err = execute(t, "serve", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--config", "--source-dir", "--published-dir", "--output-dir", "--host", "--port"} {
		if !strings.Contains(out, flag) {
			t.Errorf("missing help flag %s", flag)
		}
	}
	for _, flag := range []string{"--kubeconfig", "--proxy", "--replace"} {
		if strings.Contains(out, flag) {
			t.Errorf("unexpected flag %s", flag)
		}
	}
}

func TestConfigReloadRetainsOnlyExplicitFlags(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	file := filepath.Join(root, "config", "pager.yaml")
	write(t, file, "source-dir: ../original\noutput-dir: ../old-output\nsite: {title: Original}\n")
	a, err := app.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Log.Sync() }()
	command, _, err := NewRootCommand(a).Find([]string{"serve"})
	if err != nil {
		t.Fatal(err)
	}
	if err := command.ParseFlags([]string{"--config", file, "--source-dir", "override"}); err != nil {
		t.Fatal(err)
	}
	explicit := map[string]string{}
	command.Flags().Visit(func(f *pflag.Flag) { explicit[f.Name] = f.Value.String() })
	first, err := loadSettings(command, explicit)
	if err != nil {
		t.Fatal(err)
	}
	write(t, file, "source-dir: ../changed\noutput-dir: ../new-output\nsite: {title: Changed}\n")
	second, err := loadSettings(command, explicit)
	if err != nil {
		t.Fatal(err)
	}
	if first.Source != filepath.Join(root, "override") || second.Source != first.Source || second.Output != filepath.Join(root, "new-output") || second.Site.Title != "Changed" {
		t.Fatalf("reload provenance lost: %+v %+v", first, second)
	}
}
