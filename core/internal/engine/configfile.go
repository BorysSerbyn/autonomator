package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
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
	ownFile
	content atomic.Pointer[configRead]
}

func (n *configFile) version() string {
	if v := n.taken.Load(); v != nil {
		return v.version
	}
	return ""
}

func (n *configFile) untaken() (string, bool) {
	is := n.g.dataFolder().onDisk()
	return is.config, is.things != nil && n.differsFrom(is.config)
}

func takeConfig(_ context.Context, a *App, d dispatch.Due) (ownChange[*configFile], error) {
	was := a.graph.config().taken.Load()
	there, _ := a.graph.config().untaken()
	read, again := readConfig(a.Layout.Config())
	if again {
		d.Again(readAgain)
	}
	return func(n *configFile) (bool, error) {
		moved := holds(&n.content, *read)
		return n.took(was, there, again) || moved, nil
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
	plugins   []plugins.Plugin
	former    []config.FormerSection
	problem   *problem.Problem
}

func (*configFile) Name() string  { return "config" }
func (n *configFile) Key() string { return n.Name() }

func (g *graph) config() *configFile { return known(g, &configFile{}) }

func (n *configFile) problem() *problem.Problem { return n.read().problem }

func (n *configFile) Verdict() statustree.Verdict {
	var out []problem.Problem
	if p := n.problem(); p != nil {
		out = append(out, *p)
	}
	for _, key := range n.read().misplaced {
		out = append(out, misplacedSetting(key))
	}
	for _, former := range n.read().former {
		out = append(out, problem.Problem{What: said.T("the config file has " + former.Key + ", which isn't read from there anymore: each is a file of its own now, " + former.Now),
			Fix: said.T("move it there, or take it out of the file"), Severity: problem.Error, Quiet: true})
	}
	return statustree.Verdict{Problems: out}
}

func misplacedSetting(key string) problem.Problem {
	name, field, _ := automations.KeyOf(key)
	return problem.Problem{What: said.T("the config file sets " + key + ", which isn't read from there"),
		Fix: said.T("take it out of the file, and if you still want it: `", said.Cmd("settings", "set", automations.Key(name, field), "<value>"), "`"), Severity: problem.Error, Quiet: true}
}

func readConfig(path string) (is *configRead, again bool) {
	raw, err := os.ReadFile(path)
	read := func(string) ([]byte, error) { return raw, err }
	now := &configRead{}
	cfg, unread := config.Load(path, read)
	now.former = cfg.Former
	if unread == nil {
		now.plugins, unread = plugins.ListOf(cfg)
	}
	if unread != nil {
		now.plugins = nil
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
	return now, err != nil && !errors.Is(err, fs.ErrNotExist)
}

func (n *configFile) read() *configRead {
	if n != nil {
		if c := n.content.Load(); c != nil {
			return c
		}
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
