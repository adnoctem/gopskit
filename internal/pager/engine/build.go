package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

func Build(o Options, registry Registry) (*Snapshot, error) {
	if err := CheckOptions(&o); err != nil {
		return nil, err
	}
	ctx := Context{Options: o, reads: map[string][]byte{}}
	c := Contribution{Data: map[string]any{}}
	for _, m := range o.Site.Files {
		if err := mapping(ctx, m, &c); err != nil {
			return nil, fmt.Errorf("mapping %s:%s -> %s: %w", m.From, m.Path, m.To, err)
		}
	}
	for _, name := range sortedKeys(o.Site.Plugins) {
		factory, ok := registry[name]
		if !ok {
			return nil, fmt.Errorf("unknown plugin %q", name)
		}
		plugin, err := factory(o.Site.Plugins[name])
		if err != nil {
			return nil, fmt.Errorf("plugin %s settings: %w", name, err)
		}
		part, err := plugin.Contribute(ctx)
		if err != nil {
			return nil, fmt.Errorf("plugin %s: %w", name, err)
		}
		c.Documents = append(c.Documents, part.Documents...)
		c.Assets = append(c.Assets, part.Assets...)
		c.Navigation = append(c.Navigation, part.Navigation...)
		c.Diagnostics = append(c.Diagnostics, part.Diagnostics...)
		for _, k := range sortedKeys(part.Data) {
			if _, exists := c.Data[k]; exists {
				return nil, fmt.Errorf("duplicate plugin data key %s", k)
			}
			c.Data[k] = part.Data[k]
		}
	}
	return render(ctx, c)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func mapping(c Context, m Mapping, out *Contribution) error {
	if m.Render != "" && m.Render != "copy" && m.Render != "markdown" {
		return fmt.Errorf("unknown render mode %q", m.Render)
	}
	if m.Validate != "" && m.Validate != "yaml" && m.Validate != "json" {
		return fmt.Errorf("unknown validation %q", m.Validate)
	}
	if err := Relative(m.To, true); err != nil {
		return err
	}
	p, err := c.Resolve(Input{m.From, m.Path})
	if err != nil {
		return err
	}
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	if info.IsDir() && Within(p, c.Output) {
		return fmt.Errorf("directory mapping would consume output %s", c.Output)
	}
	return filepath.WalkDir(p, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.EqualFold(d.Name(), ".git") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink not allowed: %s", name)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("expected regular file: %s", name)
		}
		rel, err := filepath.Rel(p, name)
		if err != nil {
			return err
		}
		in, dest := m.Path, m.To
		if info.IsDir() {
			in = path.Join(in, filepath.ToSlash(rel))
			dest = path.Join(dest, filepath.ToSlash(rel))
		}
		b, err := c.Read(Input{m.From, in})
		if err != nil {
			return err
		}
		if err := validateData(b, m.Validate); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if m.Render == "markdown" && (!info.IsDir() || strings.EqualFold(path.Ext(dest), ".md")) {
			if info.IsDir() {
				dest = strings.TrimSuffix(dest, path.Ext(dest)) + ".html"
			}
			out.Documents = append(out.Documents, Document{Path: dest, Source: Input{m.From, in}, Markdown: b})
		} else {
			out.Assets = append(out.Assets, Asset{Path: dest, Bytes: b, Source: Input{m.From, in}})
		}
		return nil
	})
}

func validateData(b []byte, kind string) error {
	switch kind {
	case "":
		return nil
	case "json":
		if !json.Valid(b) {
			return fmt.Errorf("invalid JSON")
		}
		return nil
	case "yaml":
		d := yaml.NewDecoder(bytes.NewReader(b))
		for {
			var v any
			err := d.Decode(&v)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("unknown validation %q", kind)
}

// Plan is deterministic and contains hashes as well as sizes, making byte-only
// changes reviewable without writing the destination.
func (s *Snapshot) Paths() []string { return sortedKeys(s.Files) }
