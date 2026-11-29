package plugins

import (
	"fmt"
	"os"

	"github.com/adnoctem/gopskit/internal/pager/engine"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

type artifactHubConfig struct {
	Enabled   bool         `yaml:"enabled"`
	Metadata  engine.Input `yaml:"metadata"`
	To        string       `yaml:"to"`
	Baseline  engine.Input `yaml:"baseline"`
	Bootstrap bool         `yaml:"bootstrap"`
}

type artifactHub struct{ config artifactHubConfig }

func newArtifactHub(n yaml.Node) (engine.Plugin, error) {
	c := artifactHubConfig{To: "artifacthub-repo.yml"}
	if err := engine.Decode(n, &c); err != nil {
		return nil, err
	}
	return artifactHub{c}, nil
}

func repositoryID(raw []byte) (uuid.UUID, error) {
	var metadata struct {
		ID     string `yaml:"repositoryID"`
		Owners []struct {
			Name  string `yaml:"name"`
			Email string `yaml:"email"`
		} `yaml:"owners"`
	}
	if err := engine.YAML(raw, &metadata); err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.Parse(metadata.ID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("repositoryID must be a nonzero UUID")
	}
	for _, owner := range metadata.Owners {
		if owner.Name == "" || owner.Email == "" {
			return uuid.Nil, fmt.Errorf("repository owners require name and email")
		}
	}
	return id, nil
}

func (p artifactHub) Contribute(c engine.Context) (engine.Contribution, error) {
	out := engine.Contribution{}
	if !p.config.Enabled {
		return out, nil
	}
	raw, err := c.Read(p.config.Metadata)
	if err != nil {
		return out, err
	}
	id, err := repositoryID(raw)
	if err != nil {
		return out, fmt.Errorf("metadata: %w", err)
	}
	if p.config.Baseline.Path != "" {
		prior, err := c.Read(p.config.Baseline)
		if err != nil {
			if !os.IsNotExist(err) || !p.config.Bootstrap {
				return out, fmt.Errorf("baseline: %w (bootstrap: true permits an explicitly missing first publication)", err)
			}
			out.Diagnostics = append(out.Diagnostics, "artifacthub: first publication; baseline missing, preserving configured repositoryID")
		} else {
			old, err := repositoryID(prior)
			if err != nil {
				return out, fmt.Errorf("baseline: %w", err)
			}
			if old != id {
				return out, fmt.Errorf("repositoryID does not match published baseline")
			}
		}
	}
	out.Assets = []engine.Asset{{Path: p.config.To, Bytes: raw, Source: p.config.Metadata}}
	return out, nil
}
