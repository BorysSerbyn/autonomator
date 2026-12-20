package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type configFile struct {
	kindless
	g *graph
}

func (n *configFile) joined(g *graph) { n.g = g }

func (*configFile) Name() string { return "config" }

func (g *graph) config() *configFile {
	n, _ := known(g, &configFile{})
	return n
}

func (n *configFile) Problems() []problem.Problem {
	if n.g == nil {
		return nil
	}
	if _, err := n.g.app.definitions(); err != nil {
		return []problem.Problem{{What: said.T("the config file can't be read: " + err.Error()), Severity: problem.Error}}
	}
	return nil
}

func (n *configFile) Key() string { return n.Name() }
