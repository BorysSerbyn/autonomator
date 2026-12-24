package engine

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configFile struct {
	leafOfTheApp
	elements
	g       *graph
	taken   atomic.Pointer[string]
	content atomic.Pointer[configRead]
	taker   *Hook
}

func (n *configFile) joined(g *graph) { n.g = g }

func (n *configFile) sways() any { return *n.read() }

func (n *configFile) hasRead() bool { return n.taken.Load() != nil }

func (n *configFile) version() string {
	if v := n.taken.Load(); v != nil {
		return *v
	}
	return ""
}

func (n *configFile) untaken() (string, *Hook) {
	is := n.g.dataFolder().onDisk()
	if was := n.taken.Load(); is.things == nil || was != nil && *was == is.config {
		return "", nil
	}
	return is.config, n.taker
}

func takeConfig(_ context.Context, a *App, _ dispatch.Due) (ownChange[*configFile], error) {
	there, by := a.graph.config().untaken()
	if by == nil {
		return nil, nil
	}
	read := readConfig(a.Layout.Config())
	return func(n *configFile) (bool, error) {
		n.taken.Store(&there)
		return holds(&n.content, *read), nil
	}, nil
}

var followsFromTheConfig []func(is *configRead) []statustree.Node

func (n *configFile) Implies() []statustree.Node {
	var out []statustree.Node
	for _, follows := range followsFromTheConfig {
		out = append(out, follows(n.read())...)
	}
	return out
}

type configRead struct {
	values    settings.Values
	wrong     error
	misplaced []string
	remotes   map[string]*config.RemoteCore
	plugins   []plugins.Plugin
	problem   *problem.Problem
}

func (*configFile) Name() string  { return "config" }
func (n *configFile) Key() string { return n.Name() }

func (g *graph) config() *configFile {
	n, _ := known(g, &configFile{})
	return n
}

func (n *configFile) problem() *problem.Problem { return n.read().problem }

func (n *configFile) Verdict() statustree.Verdict {
	var out []problem.Problem
	if p := n.problem(); p != nil {
		out = append(out, *p)
	}
	for _, key := range n.read().misplaced {
		out = append(out, misplacedSetting(key))
	}
	return statustree.Verdict{Problems: out}
}

func misplacedSetting(key string) problem.Problem {
	name, field, _ := automations.KeyOf(key)
	return problem.Problem{What: said.T("the config file sets " + key + ", which isn't read from there"),
		Fix: said.T("take it out of the file, and if you still want it: `", said.Cmd("settings", "set", automations.Key(name, field), "<value>"), "`"), Severity: problem.Error, Quiet: true}
}

func readConfig(path string) *configRead {
	raw, err := os.ReadFile(path)
	read := func(string) ([]byte, error) { return raw, err }
	now := &configRead{}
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
	saved, wrong := (settings.Store{Path: path, Read: read}).Saved()
	values, bad := settings.ValuesOf(settings.Registry, saved)
	if bad != nil {
		bad = fmt.Errorf("config %s: %w", path, bad)
	}
	now.values, now.wrong = values, cmp.Or(wrong, bad)
	for _, key := range slices.Sorted(maps.Keys(saved)) {
		if _, _, own := automations.KeyOf(key); own {
			now.misplaced = append(now.misplaced, key)
		}
	}
	if why := cmp.Or(unread, now.wrong); why != nil {
		now.problem = &problem.Problem{What: said.T("the config file can't be read: " + why.Error()), Severity: problem.Error, Quiet: true}
	}
	return now
}

func (n *configFile) read() *configRead {
	if c := n.content.Load(); c != nil {
		return c
	}
	c := &configRead{}
	c.values, _ = settings.ValuesOf(settings.Registry, nil)
	return c
}

func (a *App) Settings() settings.Values { return a.graph.config().read().values }

func (a *App) settingsRead() (settings.Values, error) {
	c := a.graph.config().read()
	return c.values, c.wrong
}
