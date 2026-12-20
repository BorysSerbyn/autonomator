package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Plugin struct {
	name    string
	defined atomic.Pointer[plugins.Plugin]
	state   atomic.Pointer[pluginState]
	reach   atomic.Pointer[pluginReach]
	links
	met
}

func (p *Plugin) Name() string     { return p.name }
func (p *Plugin) Named() said.Text { return said.T("its plugin " + p.name) }

type pluginState struct {
	installed, strict bool
	spec              string
}

type pluginReach struct {
	spec        string
	unreachable string
	signIn      bool
	listed      bool
	offered     []*sdk.Tool
	tools       []mcp.Tool
	broken      []string
	warnings    []string
	at          time.Time
	couldnt     string
	couldntAt   time.Time
}

const reachedKept = 5 * time.Minute

func (p *Plugin) reading() *pluginReach {
	r, s := p.reach.Load(), p.state.Load()
	if r == nil || s == nil || r.spec != s.spec {
		return nil
	}
	return r
}

func reachKept(o *Plugin) bool {
	r := o.reading()
	return r != nil && r.unreachable == "" && time.Since(r.at) < reachedKept
}

func reachPlugin(ctx context.Context, a *App, o *Plugin, scheduled bool) (Mutation, error) {
	s := o.state.Load()
	if s == nil || !s.installed || scheduled && reachKept(o) || !appsRunning(a, o.name) {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, plugins.TrialTimeout)
	defer cancel()
	var list *sdk.ListToolsResult
	session, err := a.Plugins.Connect(ctx, o.name)
	if err == nil {
		list, err = session.ListTools(ctx, nil)
		_ = session.Close()
	}
	r := &pluginReach{spec: s.spec, at: time.Now()}
	var reauth *mcp.NeedsReauthError
	switch {
	case ctx.Err() != nil:
		if last := o.reading(); last != nil {
			*r = *last
		}
		r.couldnt, r.couldntAt = fmt.Sprintf("it didn't answer within %s", plugins.TrialTimeout), time.Now()
		return foundOn(o, &o.reach, *r), errors.New(r.couldnt)
	case err == nil:
		r.listed, r.offered = true, list.Tools
		r.tools, r.broken, r.warnings = plugins.Judge(list.Tools, s.strict)
	case errors.As(err, &reauth):
		r.signIn = true
	default:
		r.unreachable = words.Clip(err.Error(), words.LineCap)
	}
	return foundOn(o, &o.reach, *r), nil
}

func appsRunning(a *App, plugin string) bool {
	return !slices.ContainsFunc(pluginApps(a, plugin), func(app string) bool {
		return len(a.heldBy(app)) > 0 || !a.ExternalAppRunning(app)
	})
}

func pluginApps(a *App, plugin string) []string {
	found, _ := a.Plugins.Find(plugin)
	var out []string
	for _, d := range found.Dependencies {
		if d.App != "" && len(d.Tools) == 0 && !d.TurnedOff {
			out = append(out, d.App)
		}
	}
	return out
}

func specOf(found plugins.Plugin) string {
	b, _ := json.Marshal(found.External)
	if spec := found.External; spec != nil && spec.Dir != "" {
		if info, err := os.Stat(spec.Dir); err == nil {
			b = append(b, info.ModTime().String()...)
		}
	}
	return string(b)
}

func (p *Plugin) define(g *graph) {
	a := g.app
	found, ok := a.Plugins.Find(p.name)
	ds := declared(found.Dependencies, func(tools []string) bool { return len(tools) == 0 })
	ds.Add(&SignIn{name: p.name}, false)
	p.link(g.nodes(ds))
	p.state.Store(&pluginState{installed: ok, strict: found.External != nil && a.Plugins.Managed(*found.External), spec: specOf(found)})
}

func (p *Plugin) Problems() []problem.Problem {
	if s := p.state.Load(); s != nil && !s.installed {
		return []problem.Problem{{What: said.T("no installed plugin or server provides " + p.name), Severity: problem.Error, Blocks: true}}
	}
	r := p.reading()
	switch {
	case r == nil:
	case r.unreachable != "":
		return []problem.Problem{{What: said.T("the plugin " + p.name + " can't be reached: " + r.unreachable), Severity: problem.Error}}
	case len(r.broken) > 0:
		return []problem.Problem{{What: said.T("the plugin " + p.name + "'s tools are broken: " + strings.Join(r.broken, "; ")), Severity: problem.Error}}
	}
	return nil
}

func (*Plugin) called() string             { return "plugin" }
func (*Plugin) outcome() runstatus.Outcome { return "" }

const pluginKey = "plugin:"

func (p *Plugin) Key() string { return pluginKey + p.Name() }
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
			ds.Add(newExternalApp(d.App), d.TurnedOff)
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
	if r := p.reading(); r != nil {
		v.Tools, v.Warnings = r.tools, r.warnings
	}
	v.Dependencies = a.dependencyRows(needsBelow(p))
	return v
}

func (p *Plugin) checked(a *App, since time.Time, unopened error) PluginChecked {
	c := PluginChecked{PluginFacts: p.view(a, dependents{})}
	r, own := p.reading(), p.Problems()
	switch s := p.state.Load(); {
	case s != nil && !s.installed:
		c.Problem = own[0].What
	case r != nil && !r.couldntAt.Before(since):
		c.Problem = said.T("its tools couldn't be read: " + r.couldnt)
	case unopened != nil:
		c.Problem = said.T("its tools weren't read: ", said.TextOf(unopened))
	case r == nil || r.at.Before(since):
		c.Problem = said.T("its tools weren't read: the apps it needs aren't running")
	case len(own) > 0:
		c.Problem = own[0].What
	case r.signIn:
		c.NeedsSignIn, c.Problem = true, said.T("not signed in: ", SignInFix(p.name))
	}
	return c
}

func (g *graph) holdPlugins(d definitions) {
	for _, p := range d.plugins {
		g.hold(&Plugin{name: p.Name}).(*Plugin).defined.Store(&p)
	}
	for _, p := range allKept[*Plugin](g) {
		if !slices.ContainsFunc(d.plugins, func(def plugins.Plugin) bool { return def.Name == p.name }) {
			p.defined.Store(nil)
		}
	}
}

type pluginsAsked struct{ Names []string }

func (a *App) PluginViews(names ...string) ([]PluginFacts, error) {
	return answered[[]PluginFacts](a, &pluginsAsked{names})
}

func (q *pluginsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.app
	list := a.plugins()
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

func needsApps(a *App, plugin string) bool { return len(pluginApps(a, plugin)) > 0 }

func (a *App) plugins() []plugins.Plugin {
	if a.graph == nil {
		d, _ := a.definitions()
		return d.plugins
	}
	var out []plugins.Plugin
	for _, p := range installed[*Plugin](a.graph) {
		if def := p.defined.Load(); def != nil {
			out = append(out, *def)
		}
	}
	return slices.SortedFunc(slices.Values(out), func(x, y plugins.Plugin) int { return strings.Compare(x.Name, y.Name) })
}
