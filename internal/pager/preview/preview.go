// Package preview serves immutable pager snapshots and watches local content by
// hashing it. Polling is portable and notices renames, additions and deletions.
package preview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adnoctem/gopskit/internal/pager/engine"
)

type Load func() (engine.Options, error)
type Options struct {
	Host                   string
	Port                   int
	PollInterval, Debounce time.Duration
	Logf                   func(string, ...any)
	// Ready runs once after binding; tests and embedding callers can obtain the
	// actual URL when requesting an ephemeral port.
	Ready func(string)
}

type published struct {
	snapshot *engine.Snapshot
	version  uint64
}
type Server struct {
	current atomic.Pointer[published]
	mu      sync.Mutex
	clients map[chan struct{}]bool
}

func New(s *engine.Snapshot) *Server {
	p := &Server{clients: map[chan struct{}]bool{}}
	p.current.Store(&published{s, 1})
	return p
}

func (s *Server) Publish(snapshot *engine.Snapshot) {
	old := s.current.Load()
	s.current.Store(&published{snapshot, old.version + 1})
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	current := s.current.Load()
	snapshot := current.snapshot
	base := snapshot.BasePath
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == strings.TrimSuffix(decodeBase(base), "/") && base != "/" {
		http.Redirect(w, r, base, http.StatusTemporaryRedirect)
		return
	}
	if !strings.HasPrefix(r.URL.EscapedPath(), base) {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.EscapedPath(), base)
	if name == "__pager/events" {
		s.events(w, r)
		return
	}
	if name == "__pager/reload.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = io.WriteString(w, reloadClient)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	// URL.Path is decoded, while BasePath is URL escaped.
	name = strings.TrimPrefix(r.URL.Path, decodeBase(base))
	if strings.Contains(name, "\\") || strings.Contains(name, "\x00") {
		http.NotFound(w, r)
		return
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == ".." || segment == "." {
			http.NotFound(w, r)
			return
		}
	}
	if name == "" || strings.HasSuffix(name, "/") {
		name = path.Join(name, "index.html")
	}
	b, ok := snapshot.Files[name]
	if !ok {
		if _, exists := snapshot.Files[path.Join(name, "index.html")]; exists {
			u := *r.URL
			u.Path = strings.TrimSuffix(r.URL.Path, "/") + "/"
			http.Redirect(w, r, u.String(), http.StatusTemporaryRedirect)
			return
		}
		b, ok = snapshot.Files[name+".html"]
		if ok {
			name += ".html"
		}
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	if strings.EqualFold(path.Ext(name), ".html") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		script := []byte(`<script src="` + base + `__pager/reload.js" data-pager-version="` + strconv.FormatUint(current.version, 10) + `"></script>`)
		if index := bytes.LastIndex(b, []byte("</body>")); index >= 0 {
			out := make([]byte, 0, len(b)+len(script))
			out = append(out, b[:index]...)
			out = append(out, script...)
			b = append(out, b[index:]...)
		} else {
			b = append(append([]byte{}, b...), script...)
		}
	} else {
		w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}

func decodeBase(base string) string { // BasePath has already passed engine validation.
	p, _ := url.PathUnescape(base)
	return p
}

const reloadClient = `(()=>{const script=document.currentScript;let version=script.dataset.pagerVersion;const events=new EventSource(new URL('events',script.src));events.addEventListener('snapshot',e=>{if(e.data!==version)location.reload()});addEventListener('pagehide',()=>events.close())})();`

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	f, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unavailable", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.clients[ch] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.clients, ch); s.mu.Unlock() }()
	for {
		if _, err := fmt.Fprintf(w, "event: snapshot\ndata: %d\n\n", s.current.Load().version); err != nil {
			return
		}
		f.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-ch:
		}
	}
}

func Run(ctx context.Context, load Load, registry engine.Registry, opt Options) error {
	ip := net.ParseIP(opt.Host)
	if opt.Host == "localhost" {
		ip = net.ParseIP("127.0.0.1")
	}
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("preview host must be localhost or a loopback IP")
	}
	if opt.Port < 0 || opt.Port > 65535 {
		return fmt.Errorf("invalid preview port")
	}
	if opt.PollInterval <= 0 || opt.Debounce < 0 {
		return fmt.Errorf("poll-interval must be positive and debounce nonnegative")
	}
	if opt.Logf == nil {
		opt.Logf = func(string, ...any) {}
	}
	o, err := load()
	if err != nil {
		return err
	}
	snapshot, err := engine.Build(o, registry)
	if err != nil {
		return err
	}
	for _, d := range snapshot.Diagnostics {
		opt.Logf("%s", d)
	}
	p := New(snapshot)
	listener, err := net.Listen("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(opt.Port)))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: p, ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	defer func() { _ = listener.Close() }()
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	address := "http://" + listener.Addr().String() + snapshot.BasePath
	opt.Logf("Preview: %s", address)
	if opt.Ready != nil {
		opt.Ready(address)
	}
	prior := fingerprint(o)
	var changed time.Time
	tick := time.NewTicker(opt.PollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			return server.Shutdown(shutdown)
		case err := <-errs:
			if err == http.ErrServerClosed {
				return nil
			}
			return err
		case now := <-tick.C:
			next := fingerprint(o)
			if next != prior {
				prior = next
				changed = now
				continue
			}
			if changed.IsZero() || now.Sub(changed) < opt.Debounce {
				continue
			}
			changed = time.Time{}
			candidate, err := load()
			if err == nil {
				o = candidate
				prior = fingerprint(o)
				snapshot, err = engine.Build(candidate, registry)
			}
			if err != nil {
				opt.Logf("Rebuild failed; serving last successful snapshot: %v", err)
				continue
			}
			o = candidate
			prior = fingerprint(o)
			p.Publish(snapshot)
			for _, d := range snapshot.Diagnostics {
				opt.Logf("%s", d)
			}
			opt.Logf("Rebuilt %d files; preview %s%s", len(snapshot.Files), "http://"+listener.Addr().String(), snapshot.BasePath)
		}
	}
}

func fingerprint(o engine.Options) [32]byte {
	h := sha256.New()
	for _, root := range []string{o.Source, o.Published, o.Config} {
		if root == "" {
			continue
		}
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				_, _ = fmt.Fprintf(h, "%s error %v\n", p, err)
				return nil
			}
			if o.Output != "" && engine.Within(o.Output, p) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if name == ".git" || name == ".cache" || name == "cache" || strings.HasPrefix(name, ".pager-") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			_, _ = fmt.Fprintf(h, "%s %s\n", p, d.Type())
			if d.Type().IsRegular() {
				f, e := os.Open(p)
				if e != nil {
					_, _ = fmt.Fprint(h, e)
				} else {
					_, _ = io.Copy(h, f)
					_ = f.Close()
				}
			}
			return nil
		})
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum
}
