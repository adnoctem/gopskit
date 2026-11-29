package app

import (
	"github.com/adnoctem/gopskit/pkg/log"
	"github.com/adnoctem/gopskit/pkg/stamp"
)

const Name = "pager"

// State deliberately has no core.API, Kubernetes, proxy, or executor dependency.
type State struct {
	Log   *log.Logger
	Stamp *stamp.Stamps
}

func New() (*State, error) {
	return &State{Log: log.New(log.WithOutputPaths("stderr")), Stamp: stamp.New()}, nil
}
