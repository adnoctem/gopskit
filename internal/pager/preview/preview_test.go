package preview

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adnoctem/gopskit/internal/pager/engine"
)

func TestHandlerBasePathRedirectAndReload(t *testing.T) {
	s := &engine.Snapshot{BasePath: "/charts/", Files: map[string][]byte{"index.html": []byte("<body>Home</body>"), "demo/index.html": []byte("<body>Demo</body>"), "guide.html": []byte("Guide")}}
	p := New(s)
	for _, test := range []struct {
		url      string
		code     int
		contains string
	}{{"/", 404, ""}, {"/charts", 307, "/charts/"}, {"/charts/", 200, "__pager/reload.js"}, {"/charts/demo", 307, "/charts/demo/"}, {"/charts/demo/", 200, "Demo"}, {"/charts/guide", 200, "Guide"}, {"/charts/__pager/reload.js", 200, "EventSource"}, {"/charts/../index.html", 404, ""}} {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("GET", test.url, nil))
		if w.Code != test.code || !strings.Contains(w.Body.String(), test.contains) {
			t.Errorf("%s: %d %s", test.url, w.Code, w.Body.String())
		}
	}
	if strings.Contains(string(s.Files["index.html"]), "__pager") {
		t.Fatal("handler mutated snapshot")
	}
}

func TestPollingRebuildSSEFailuresConfigAndShutdown(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.MkdirAll(filepath.Join(source, "pages"), 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(source, "pages", "index.md")
	config := filepath.Join(root, "pager.yaml")
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(file, "# First\n")
	write(config, "Title A")
	published := filepath.Join(source, "dist", "published")
	if err := os.MkdirAll(published, 0755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(published, "index.yaml"), "apiVersion: v1\nentries: {}\n")
	o := engine.Options{Source: source, Published: published, Output: filepath.Join(source, "dist", "pages"), Config: config, Site: engine.Site{BaseURL: "/charts/", Files: []engine.Mapping{{Path: "pages", To: ".", Render: "markdown"}, {From: "published", Path: "index.yaml", To: "index.yaml", Validate: "yaml"}}}}
	load := func() (engine.Options, error) {
		copy := o
		b, err := os.ReadFile(config)
		copy.Site.Title = string(b)
		return copy, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan string, 1)
	done := make(chan error, 1)
	var mu sync.Mutex
	var messages []string
	go func() {
		done <- Run(ctx, load, nil, Options{Host: "127.0.0.1", Port: 0, PollInterval: 15 * time.Millisecond, Debounce: 20 * time.Millisecond, Ready: func(u string) { ready <- u }, Logf: func(f string, args ...any) { mu.Lock(); messages = append(messages, f); mu.Unlock() }})
	}()
	var address string
	select {
	case address = <-ready:
	case err := <-done:
		t.Fatalf("serve: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("start timeout")
	}
	client := &http.Client{Timeout: 2 * time.Second}
	get := func(p string) (string, int) {
		t.Helper()
		r, err := client.Get(address + p)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Body.Close() }()
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(b), r.StatusCode
	}
	await := func(p, want string, code int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			b, status := get(p)
			if status == code && strings.Contains(b, want) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timeout waiting for %s %d %s", p, code, want)
	}
	await("", "First", 200)
	req, _ := http.NewRequestWithContext(ctx, "GET", address+"__pager/events", nil)
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	events := make(chan string, 20)
	go func() {
		scanner := bufio.NewScanner(response.Body)
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "data:") {
				events <- scanner.Text()
			}
		}
	}()
	select {
	case event := <-events:
		if event != "data: 1" {
			t.Fatal(event)
		}
	case <-time.After(time.Second):
		t.Fatal("missing initial SSE")
	}
	write(file, "# Second\n")
	await("", "Second", 200)
	select {
	case event := <-events:
		if event != "data: 2" {
			t.Fatal(event)
		}
	case <-time.After(time.Second):
		t.Fatal("missing reload SSE")
	}
	write(filepath.Join(source, "pages", "new.md"), "# New\n")
	await("new.html", "New", 200)
	if err := os.Rename(filepath.Join(source, "pages", "new.md"), filepath.Join(source, "pages", "renamed.md")); err != nil {
		t.Fatal(err)
	}
	await("renamed.html", "New", 200)
	await("new.html", "", 404)
	if err := os.Remove(filepath.Join(source, "pages", "renamed.md")); err != nil {
		t.Fatal(err)
	}
	await("renamed.html", "", 404)
	write(config, "Title B")
	await("", "Title B", 200)
	write(filepath.Join(published, "index.yaml"), "# new publication\napiVersion: v1\nentries: {}\n")
	await("index.yaml", "new publication", 200)
	write(file, "[broken](absent.md)")
	deadline := time.Now().Add(3 * time.Second)
	failed := false
	for time.Now().Before(deadline) {
		mu.Lock()
		for _, m := range messages {
			if strings.Contains(m, "Rebuild failed") {
				failed = true
			}
		}
		mu.Unlock()
		if failed {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !failed {
		t.Fatal("missing rebuild error")
	}
	await("", "Second", 200)
	write(file, "# Recovered\n")
	await("", "Recovered", 200)
	if _, err := os.Stat(o.Output); !os.IsNotExist(err) {
		t.Fatal("preview wrote production output")
	}
	if err := os.MkdirAll(o.Output, 0755); err != nil {
		t.Fatal(err)
	}
	before := fingerprint(o)
	write(filepath.Join(o.Output, "ignored.html"), "output noise")
	after := fingerprint(o)
	if before != after {
		t.Fatal("output affects watcher fingerprint")
	}
	write(filepath.Join(source, ".git"), "gitdir: first")
	before = fingerprint(o)
	write(filepath.Join(source, ".git"), "gitdir: changed")
	if before != fingerprint(o) {
		t.Fatal("worktree Git metadata affects watcher fingerprint")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("shutdown timeout")
	}
}

func TestRejectPublicHost(t *testing.T) {
	err := Run(context.Background(), func() (engine.Options, error) { t.Fatal("loaded before checking host"); return engine.Options{}, nil }, nil, Options{Host: "0.0.0.0", PollInterval: time.Second})
	if err == nil {
		t.Fatal("non-loopback allowed")
	}
}
