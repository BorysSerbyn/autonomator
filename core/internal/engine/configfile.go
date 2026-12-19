package engine

import (
	"errors"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type configFile struct {
	kindless
	unreadable atomic.Pointer[string]
}

func (*configFile) Name() string { return "config" }

func (g *graph) config() *configFile {
	n, _ := known(g, &configFile{})
	return n
}

func (n *configFile) read(err error) {
	why := ""
	if err != nil {
		why = err.Error()
	}
	n.unreadable.Store(&why)
}

func (n *configFile) err() error {
	if why := n.unreadable.Load(); why != nil && *why != "" {
		return errors.New(*why)
	}
	return nil
}

func (n *configFile) Problems() []problem.Problem {
	if err := n.err(); err != nil {
		return []problem.Problem{{What: said.T("the config file can't be read: " + err.Error()), Severity: problem.Error}}
	}
	return nil
}
