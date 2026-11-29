// Package engine assembles portable static sites. Plugins contribute ordinary
// documents, assets and data; only this package renders and writes destinations.
package engine

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Input struct {
	From string `yaml:"from"`
	Path string `yaml:"path"`
}

type Mapping struct {
	From     string `yaml:"from"`
	Path     string `yaml:"path"`
	To       string `yaml:"to"`
	Render   string `yaml:"render"`
	Validate string `yaml:"validate"`
}

type Repository struct {
	URL  string `yaml:"url"`
	Path string `yaml:"path"`
}

type Site struct {
	Title       string               `yaml:"title"`
	Description string               `yaml:"description"`
	BaseURL     string               `yaml:"base-url"`
	Layout      string               `yaml:"layout"`
	Repository  Repository           `yaml:"repository"`
	Files       []Mapping            `yaml:"files"`
	Plugins     map[string]yaml.Node `yaml:"plugins"`
}

type Options struct {
	Source, Published, Output, Config string
	Site                              Site
}

// Context exposes checked filesystem access to compiled-in plugins. It is scoped
// to one build; plugins must finish reading and validating before contributing.
type Context struct {
	Options
	reads map[string][]byte
}

func (c Context) Resolve(in Input) (string, error) {
	root := c.Source
	switch in.From {
	case "", "source":
	case "published":
		root = c.Published
	default:
		return "", fmt.Errorf("unknown input root %q", in.From)
	}
	if root == "" {
		return "", fmt.Errorf("%s root is required for %q", in.From, in.Path)
	}
	if err := Relative(in.Path, true); err != nil {
		return "", err
	}
	p := filepath.Join(root, filepath.FromSlash(in.Path))
	if c.Output != "" && Within(c.Output, p) {
		return "", fmt.Errorf("input %q is inside output", p)
	}
	if err := NoSymlinks(p); err != nil {
		return "", err
	}
	return p, nil
}

func (c Context) Read(in Input) ([]byte, error) {
	p, err := c.Resolve(in)
	if err != nil {
		return nil, err
	}
	if b, ok := c.reads[p]; ok {
		return bytes.Clone(b), nil
	}
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file: %s", p)
	}
	b, err := os.ReadFile(p)
	if err == nil && c.reads != nil {
		c.reads[p] = bytes.Clone(b)
	}
	return b, err
}

// HTML is trusted template output, never metadata or unvalidated URLs.
type Document struct {
	Path, Title, Layout string
	Source              Input
	Markdown            []byte
	HTML                template.HTML
	Before, After       template.HTML
}

type Asset struct {
	Path   string
	Bytes  []byte
	Source Input
}
type Navigation struct{ Title, URL string }
type Contribution struct {
	Documents   []Document
	Assets      []Asset
	Data        map[string]any
	Navigation  []Navigation
	Diagnostics []string
}

type Plugin interface {
	Contribute(Context) (Contribution, error)
}
type Factory func(yaml.Node) (Plugin, error)
type Registry map[string]Factory

// Decode rejects misspelled fields even for disabled plugins.
func Decode(node yaml.Node, out any) error {
	if node.Kind == yaml.DocumentNode && len(node.Content) == 1 {
		node = *node.Content[0]
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("plugin settings must be a mapping")
	}
	b, err := yaml.Marshal(&node)
	if err != nil {
		return err
	}
	return StrictYAML(b, out)
}

func StrictYAML(b []byte, out any) error {
	return decodeYAML(b, out, true)
}

// YAML decodes a single input document, allowing upstream metadata fields that
// are not consumed by a plugin. Config documents use StrictYAML instead.
func YAML(b []byte, out any) error {
	return decodeYAML(b, out, false)
}

func decodeYAML(b []byte, out any, strict bool) error {
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(strict)
	if err := d.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("expected one YAML document")
	}
	return nil
}

type Snapshot struct {
	Files       map[string][]byte
	BasePath    string
	Diagnostics []string
}

type Page struct {
	Site                  Site
	Title, Path, BasePath string
	Content               template.HTML
	Data                  map[string]any
	Navigation            []Navigation
}
