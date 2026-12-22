package engine

import (
	"cmp"
	"os"
	"reflect"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configFile struct {
	kindless
	content atomic.Pointer[configRead]
}

type configRead struct {
	saved   map[string]any
	err     error
	values  settings.Values
	wrong   error
	remotes map[string]*config.RemoteCore
	plugins []plugins.Plugin
	problem *problem.Problem
}

func (*configFile) Name() string  { return "config" }
func (n *configFile) Key() string { return n.Name() }

func (g *graph) config() *configFile {
	n, _ := known(g, &configFile{})
	return n
}

func (n *configFile) problem() *problem.Problem { return n.read().problem }

func (n *configFile) Verdict() statustree.Verdict {
	if p := n.problem(); p != nil {
		return statustree.Verdict{Problems: []problem.Problem{*p}}
	}
	return statustree.Verdict{}
}

func (n *configFile) takeIn(path string) (now *configRead, moved bool) {
	raw, err := os.ReadFile(path)
	read := func(string) ([]byte, error) { return raw, err }
	now = &configRead{}
	cfg, unread := config.Load(path, read)
	if unread == nil {
		now.remotes = map[string]*config.RemoteCore{}
		for name, r := range cfg.Remotes {
			now.remotes[name] = &r
		}
		now.plugins, unread = plugins.ListOf(cfg)
	}
	if unread != nil {
		now.remotes, now.plugins = nil, nil
	}
	now.saved, now.err = (settings.Store{Path: path, Read: read}).Saved()
	now.values, now.wrong = settings.Store{Path: path, From: now.from}.Values()
	if why := cmp.Or(unread, now.err, now.wrong); why != nil {
		now.problem = &problem.Problem{What: said.T("the config file can't be read: " + why.Error()), Severity: problem.Error}
	}
	if was := n.content.Load(); reflect.DeepEqual(was, now) {
		return was, false
	}
	n.content.Store(now)
	return now, true
}

func (c *configRead) from() (map[string]any, error) { return c.saved, c.err }

func (n *configFile) read() *configRead {
	if c := n.content.Load(); c != nil {
		return c
	}
	c := &configRead{}
	c.values, _ = settings.Store{From: c.from}.Values()
	return c
}

func (a *App) Settings() settings.Values { return a.graph.config().read().values }

func (a *App) settingsRead() (settings.Values, error) {
	c := a.graph.config().read()
	return c.values, c.wrong
}

func (a *App) settingsWith(defs []settings.Setting) settings.Store {
	return settings.Store{Path: a.Layout.Config(), Extra: defs, From: a.graph.config().read().from}
}
