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

func (n *configFile) Verdict() statustree.Verdict {
	if n.g == nil {
		return statustree.Verdict{}
	}
	a := n.g.app
	_, err := a.definitions()
	if err == nil {
		_, err = a.settingsRead()
	}
	if err != nil {
		return statustree.Verdict{Problems: []problem.Problem{{What: said.T("the config file can't be read: " + err.Error()), Severity: problem.Error}}}
	}
	return statustree.Verdict{}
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

func (g *graph) configWritten(write func() error) (effect, error) {
	if err := g.app.configWritten(write); err != nil {
		return effect{}, err
	}
	return changed(g.top()), nil
}

func (a *App) writesConfig(w func() error) error {
	if a.graph == nil {
		return errors.New("only the daemon writes the config file")
	}
	return a.change(configWrite(w))
}

type configWrite func() error

func (w configWrite) apply(g *graph) (effect, error) { return g.configWritten(w) }
