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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type Plugin struct {
	name  string
	state atomic.Pointer[pluginState]
	reach atomic.Pointer[pluginReach]
	links
	met
}

func (p *Plugin) Name() string           { return p.name }
func (p *Plugin) Key() string            { return dependencyKey(p) }
func (*Plugin) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (p *Plugin) Named() said.Text       { return said.T("its plugin " + p.name) }

type pluginState struct{ installed bool }

type pluginReach struct {
	unreachable string
	at          time.Time
}

const (
	reachTimeout = 30 * time.Second
	reachedKept  = 5 * time.Minute
)

func reachKept(o *Plugin) bool {
	r := o.reach.Load()
	return r != nil && r.unreachable == "" && time.Since(r.at) < reachedKept
}

func reachPlugin(ctx context.Context, a *App, o *Plugin) error {
	if s := o.state.Load(); s == nil || !s.installed || needsApps(a, o.name) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, reachTimeout)
	defer cancel()
	session, err := a.Plugins.Connect(ctx, o.name)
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

func (p *Plugin) define(g *graph) {
	a := g.current()
	found, ok := a.Plugins.Find(p.name)
	ds := declared(found.Dependencies, func(tools []string) bool { return len(tools) == 0 })
	ds.Add(&SignIn{name: p.name}, false)
	p.link(g.nodes(ds))
	p.state.Store(&pluginState{ok})
}

func (p *Plugin) Problems() []problem.Problem {
	if s := p.state.Load(); s != nil && !s.installed {
		return []problem.Problem{{What: said.T("no installed plugin or server provides " + p.name), Severity: problem.Error, Blocks: true}}
	}
	if r := p.reach.Load(); r != nil && r.unreachable != "" {
		return []problem.Problem{{What: said.T("the plugin " + p.name + " can't be reached: " + r.unreachable), Severity: problem.Error}}
	}
	return nil
}

func (*Plugin) outcome() runstatus.Outcome { return "" }
func (*Plugin) called() string             { return "plugin" }
func (p *Plugin) describe(a *App, r *DependencyFacts) {
	v := p.view(a, dependents{})
	v.Dependencies = nil
	r.Plugin = &v
}

func declared(list []pluginapi.Dependency, needed func(tools []string) bool) Dependencies {
	var ds Dependencies
	for _, d := range list {
		if !needed(d.Tools) {
			continue
		}
		switch {
		case d.Permission != "":
			ds.Add(&Permission{id: d.Permission}, false)
		case d.Server != "":
			ds.Add(&Plugin{name: d.Server}, false)
		default:
			ds.Add(&ExternalApp{name: d.App}, d.TurnedOff)
		}
	}
	return ds
}

func pluginDependencies(a *App, r prompts.Prompt) Dependencies {
	var ds Dependencies
	for _, s := range r.Servers {
		ds.Add(&Plugin{name: s}, false)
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

func (p *Plugin) view(a *App, users dependents) PluginFacts {
	found, _ := a.Plugins.Find(p.name)
	v := PluginViewOf(found.Plugin)
	v.Name, v.AccountOf, v.Dependents, v.Problems = p.name, found.AccountOf, users.on(p), problem.Reasons(statustree.ProblemsBelow(p))
	v.Dependencies = a.dependencyRows(needsBelow(p))
	return v
}

func (g *graph) holdPlugins() {
	for _, p := range g.current().Plugins.List {
		g.hold(&Plugin{name: p.Name})
	}
}

type pluginsAsked struct{ Names []string }

func (a *App) PluginViews(names ...string) ([]PluginFacts, error) {
	return answered[[]PluginFacts](a, &pluginsAsked{names})
}

func (q *pluginsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	list := slices.SortedFunc(slices.Values(a.Plugins.List), func(x, y plugins.Plugin) int { return strings.Compare(x.Name, y.Name) })
	users := g.dependents()
	out := []PluginFacts{}
	for _, p := range list {
		if len(q.Names) == 0 || slices.Contains(q.Names, p.Name) {
			n, _ := known(g, &Plugin{name: p.Name})
			out = append(out, n.view(a, users))
		}
	}
	return out, nil
}

func needsApps(a *App, plugin string) bool {
	found, _ := a.Plugins.Find(plugin)
	return slices.ContainsFunc(found.Dependencies, func(d pluginapi.Dependency) bool {
		return d.Permission == "" && len(d.Tools) == 0 && !d.TurnedOff
	})
}
