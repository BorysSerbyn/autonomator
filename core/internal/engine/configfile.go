package engine

import (
	"errors"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configFile struct {
	kindless
	unreadable atomic.Pointer[string]
	settings   atomic.Pointer[map[string]any]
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

func (a *App) Settings() (settings.Values, error) {
	return a.settingsWith(nil).Values()
}

func (a *App) settingsWith(defs []settings.Setting) settings.Store {
	st := settings.Store{Path: a.Layout.Config(), Extra: defs}
	if a.graph != nil {
		if saved := a.graph.config().settings.Load(); saved != nil {
			st.Loaded = *saved
		}
	}
	return st
}

func (n *configFile) Key() string { return n.Name() }
