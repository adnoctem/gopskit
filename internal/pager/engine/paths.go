package engine

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const Marker = ".pager-output"
const markerContents = "GOpsKit pager output v1\n"

// Relative uses slash paths on every platform and rejects Windows spellings even
// on Unix. A config cannot become unsafe simply by moving to another machine.
func Relative(p string, directory bool) error {
	if p == "" || strings.ContainsAny(p, "\\:\x00?#<>\"|*\r\n\t") || path.IsAbs(p) {
		return fmt.Errorf("expected safe relative path, got %q", p)
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." || strings.EqualFold(part, ".git") || strings.EqualFold(part, Marker) || strings.HasSuffix(part, ".") && part != "." || strings.HasSuffix(part, " ") {
			return fmt.Errorf("unsafe path %q", p)
		}
		base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
			return fmt.Errorf("nonportable path %q", p)
		}
	}
	if !directory && path.Clean(p) == "." {
		return fmt.Errorf("expected file path: %q", p)
	}
	return nil
}

func Within(root, p string) bool {
	r, err := filepath.Rel(root, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

// NoSymlinks checks every existing component, including ancestors of a missing
// destination. This is a safety check, not protection against a hostile process
// concurrently replacing directories (see the documented single-writer limit).
func NoSymlinks(p string) error {
	p, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	for {
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed: %s", p)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return nil
		}
		p = parent
	}
}

func CheckOptions(o *Options) error {
	for _, ptr := range []*string{&o.Source, &o.Published, &o.Output, &o.Config} {
		if *ptr == "" {
			continue
		}
		p, err := filepath.Abs(*ptr)
		if err != nil {
			return err
		}
		*ptr = filepath.Clean(p)
		if err := NoSymlinks(*ptr); err != nil {
			return err
		}
	}
	if o.Source == "" || o.Output == "" {
		return fmt.Errorf("source-dir and output-dir are required")
	}
	for p := o.Output; ; p = filepath.Dir(p) {
		if strings.EqualFold(filepath.Base(p), ".git") {
			return fmt.Errorf("output cannot be inside Git metadata: %s", o.Output)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	for _, p := range []string{o.Source, o.Published} {
		if p == "" {
			continue
		}
		if Within(o.Output, p) {
			return fmt.Errorf("output contains input root: %s", p)
		}
		info, err := os.Stat(p)
		if p == o.Published && os.IsNotExist(err) {
			// An unused optional published root need not exist (disabled plugins
			// must not introduce runtime input requirements).
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("input root is not a directory: %s", p)
		}
	}
	if o.Published != "" && Within(o.Published, o.Output) {
		return fmt.Errorf("output is inside published root")
	}
	if o.Config != "" && Within(o.Output, o.Config) {
		return fmt.Errorf("output contains configuration")
	}
	if filepath.Dir(o.Output) == o.Output {
		return fmt.Errorf("output cannot be filesystem root")
	}
	if home, _ := os.UserHomeDir(); o.Output == home {
		return fmt.Errorf("output cannot be home directory")
	}
	return checkOutputTree(o.Output)
}

func checkOutputTree(p string) error {
	return filepath.WalkDir(p, func(name string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) && name == p {
			return nil
		}
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("output contains symlink: %s", name)
		}
		if strings.EqualFold(d.Name(), ".git") {
			return fmt.Errorf("output is or contains a checkout: %s", name)
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("output contains nonregular file: %s", name)
		}
		return nil
	})
}

// CheckDestination distinguishes an empty directory from generated output. Force
// never grants permission to remove arbitrary user directories.
func CheckDestination(p string, force bool) error {
	if err := NoSymlinks(p); err != nil {
		return err
	}
	if err := checkOutputTree(p); err != nil {
		return err
	}
	entries, err := os.ReadDir(p)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	if !force {
		return fmt.Errorf("output exists; use --force to replace pager-generated output: %s", p)
	}
	b, err := os.ReadFile(filepath.Join(p, Marker))
	if err != nil || string(b) != markerContents {
		return fmt.Errorf("refusing to replace output without pager ownership marker: %s", p)
	}
	return nil
}
