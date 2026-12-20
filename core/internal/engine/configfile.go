package engine

import (
	"errors"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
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

func (a *App) configWritten(write func() error) error {
	err := write()
	if raw, rerr := os.ReadFile(a.Layout.Config()); rerr == nil {
		a.files.Put(a.Layout.Config(), raw)
	} else {
		a.files.Drop(a.Layout.Config())
	}
	return err
}

type configChange struct{}

func (configChange) writesFiles() {}

func (configChange) changed(g *graph) []statustree.Node { return []statustree.Node{g.top()} }

func (a *App) writesConfig(w func() error) error {
	if a.graph == nil {
		return errors.New("only the daemon writes the config file")
	}
	return a.change(configWrite(w))
}

type configWrite func() error

func (w configWrite) apply(g *graph) error { return g.app.configWritten(w) }

func (configWrite) writesFiles() {}

func (configWrite) changed(g *graph) []statustree.Node { return []statustree.Node{g.top()} }
