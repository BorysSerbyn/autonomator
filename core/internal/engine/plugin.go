package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type Plugin struct{ name string }

func (p Plugin) Name() string           { return p.name }
func (Plugin) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (p Plugin) Named() said.Text       { return said.T("its plugin " + p.name) }

type pluginObject struct {
	def   Plugin
	state atomic.Pointer[pluginState]
	reach atomic.Pointer[pluginReach]
	edges
}

type pluginState struct{ installed bool }

type pluginReach struct {
	unreachable string
	at          time.Time
}

const (
	reachTimeout = 30 * time.Second
	reachedKept  = 5 * time.Minute
)

func reachKept(n Node) bool {
	r := n.(*pluginObject).reach.Load()
	return r != nil && r.unreachable == "" && time.Since(r.at) < reachedKept
}

func reachPlugin(ctx context.Context, a *App, n Node) error {
	o := n.(*pluginObject)
	if s := o.state.Load(); s == nil || !s.installed || slices.ContainsFunc(o.def.Dependencies(a), func(r row) bool { _, app := r.Dependency.(ExternalApp); return app }) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, reachTimeout)
	defer cancel()
	session, err := a.Plugins.Connect(ctx, o.def.name)
	if err == nil {
		_, err = session.ListTools(ctx, nil)
		_ = session.Close()
	}
	var reauth *mcp.NeedsReauthError
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("it didn't answer within %s", reachTimeout)
	case err == nil || errors.As(err, &reauth):
		o.reach.Store(&pluginReach{at: time.Now()})
	default:
		o.reach.Store(&pluginReach{unreachable: words.Clip(err.Error(), words.LineCap), at: time.Now()})
	}
	return nil
}

func (p Plugin) object() object { return &pluginObject{def: p} }

func (o *pluginObject) Name() string             { return o.def.name }
func (o *pluginObject) Target() runstatus.Target { return o.def.Target() }
func (o *pluginObject) Key() string              { return objectKey(o.def) }
func (o *pluginObject) definition() Dependency   { return o.def }

func (o *pluginObject) gather(_ context.Context, a *App) error {
	_, ok := a.Plugins.Find(o.def.name)
	o.state.Store(&pluginState{ok})
	return nil
}

func (o *pluginObject) Problems() []problem.Problem {
	if s := o.state.Load(); s != nil && !s.installed {
		return []problem.Problem{{What: said.T("no installed plugin or server provides " + o.def.name), Severity: problem.Error, Blocks: true}}
	}
	if r := o.reach.Load(); r != nil && r.unreachable != "" {
		return []problem.Problem{{What: said.T("the plugin " + o.def.name + " can't be reached: " + r.unreachable), Severity: problem.Error}}
	}
	return nil
}

func (Plugin) outcome() runstatus.Outcome { return "" }
func (Plugin) untrusted(*App) said.Text   { return said.Text{} }
func (Plugin) called() string             { return "plugin" }
func (p Plugin) describe(a *App, r *DependencyFacts) {
	v := p.view(a, dependents{})
	v.Dependencies = nil
	r.Plugin = &v
}

func (p Plugin) Dependencies(a *App) Dependencies {
	found, _ := a.Plugins.Find(p.name)
	ds := declared(found.Dependencies, func(tools []string) bool { return len(tools) == 0 })
	ds.Add(SignIn(p), false)
	return ds
}

func declared(list []pluginapi.Dependency, needed func(tools []string) bool) Dependencies {
	var ds Dependencies
	for _, d := range list {
		if !needed(d.Tools) {
			continue
		}
		switch {
		case d.Permission != "":
			ds.Add(Permission{d.Permission}, false)
		case d.Server != "":
			ds.Add(Plugin{d.Server}, false)
		default:
			ds.Add(ExternalApp{d.App}, d.TurnedOff)
		}
	}
	return ds
}

func pluginDependencies(a *App, r prompts.Prompt) Dependencies {
	var ds Dependencies
	for _, s := range r.Servers {
		ds.Add(Plugin{s}, false)
		found, _ := a.Plugins.Find(s)
		ds = append(ds, declared(found.Dependencies, func(tools []string) bool {
			return slices.ContainsFunc(tools, func(t string) bool { return slices.Contains(r.Tools, t) })
		})...)
	}
	return ds
}

func PluginViewOf(p pluginapi.Plugin) PluginFacts {
	v := PluginFacts{Name: p.Name, Description: p.Description}
	switch spec := p.External; {
	case spec != nil && config.Remote(*spec):
		v.Kind, v.Endpoint = "remote", spec.URL
	case spec != nil:
		v.Kind, v.Endpoint = "local", spec.Command
	case p.InProcess != nil:
		v.Kind = "in-process"
	}
	return v
}

func (p Plugin) view(a *App, users dependents) PluginFacts {
	found, _ := a.Plugins.Find(p.name)
	v := PluginViewOf(found.Plugin)
	v.Name, v.AccountOf, v.Dependents = p.name, found.AccountOf, users.on(p)
	v.Dependencies = a.dependencyRows(p.Dependencies(a).needs(a))
	return v
}

type pluginsAsked struct{ Names []string }

func (a *App) PluginViews(names ...string) ([]PluginFacts, error) {
	return answered[[]PluginFacts](a, &pluginsAsked{names})
}

func (q *pluginsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	list := slices.SortedFunc(slices.Values(a.Plugins.List), func(x, y plugins.Plugin) int { return strings.Compare(x.Name, y.Name) })
	users := a.dependents()
	out := []PluginFacts{}
	for _, p := range list {
		if len(q.Names) == 0 || slices.Contains(q.Names, p.Name) {
			out = append(out, Plugin{p.Name}.view(a, users))
		}
	}
	return out, users.err
}
