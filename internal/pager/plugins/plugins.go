// Package plugins registers pager's optional built-ins. No dynamic loading,
// commands, network fetches or Kubernetes clients participate in this lifecycle.
package plugins

import "github.com/adnoctem/gopskit/internal/pager/engine"

func Registry() engine.Registry {
	return engine.Registry{"helm": newHelm, "artifacthub": newArtifactHub}
}
