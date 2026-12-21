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
	name  string
	g     *graph
	reach atomic.Pointer[pluginReach]
	met
}

func (p *Plugin) joined(g *graph) { p.g = g }

func (p *Plugin) Name() string     { return p.name }
func (p *Plugin) Named() said.Text { return said.T("its plugin " + p.name) }

type pluginState struct {
	installed, strict bool
	spec              string
}

type pluginReach struct {
	spec        string
	builtAt     string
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

func (p *Plugin) found() (plugins.Plugin, bool) {
	if p.g == nil {
		return plugins.Plugin{}, false
	}
	return p.g.app.Plugins.Find(p.name)
}

func (p *Plugin) state() pluginState {
	found, ok := p.found()
	return pluginState{installed: ok, strict: ok && found.External != nil && p.g.app.Plugins.Managed(*found.External), spec: specOf(found)}
}

func (p *Plugin) reading() *pluginReach {
	r := p.reach.Load()
	if r == nil || r.spec != p.state().spec {
		return nil
	}
	return r
}

func reachKept(o *Plugin) bool {
	r := o.reading()
	found, _ := o.found()
	return r != nil && r.unreachable == "" && time.Since(r.at) < reachedKept && r.builtAt == builtAt(found)
}

func reachPlugin(ctx context.Context, a *App, o *Plugin, scheduled bool) (Mutation, error) {
	s := o.state()
	if !s.installed || scheduled && reachKept(o) || !appsRunning(a, o.name) {
		return nil, nil
	}
	found, _ := o.found()
	ctx, cancel := context.WithTimeout(ctx, plugins.TrialTimeout)
	defer cancel()
	var list *sdk.ListToolsResult
	session, err := a.Plugins.Connect(ctx, o.name)
	if err == nil {
		list, err = session.ListTools(ctx, nil)
		_ = session.Close()
	}
	r := &pluginReach{spec: s.spec, builtAt: builtAt(found), at: time.Now()}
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
	return string(b)
}

func builtAt(found plugins.Plugin) string {
	if spec := found.External; spec != nil && spec.Dir != "" {
		if info, err := os.Stat(spec.Dir); err == nil {
			return info.ModTime().String()
		}
	}
	return ""
}

func (p *Plugin) needs() Dependencies {
	found, _ := p.found()
	ds := declared(found.Dependencies, func(tools []string) bool { return len(tools) == 0 })
	ds.Add(&SignIn{name: p.name}, false)
	return ds
}

func (p *Plugin) edges() []edge {
	if p.g == nil {
		return nil
	}
	return p.g.lookup(p.needs())
}

func (p *Plugin) Below() []statustree.Node { return below(p.edges()) }

func (p *Plugin) Problems() []problem.Problem {
	if !p.state().installed {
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

func promptDependencies(a *App, r prompts.Prompt) Dependencies {
	var ds Dependencies
	for _, s := range r.Servers {
		ds.Add(&Plugin{name: s}, false)
		found, _ := a.Plugins.Find(s)
		ds = append(ds, declared(found.Dependencies, func(tools []string) bool {
			return slices.ContainsFunc(tools, func(t string) bool { return slices.Contains(r.Tools, t) })
		})...)
	}
	if slices.Contains(r.Tools, NotifyTool) {
		ds.Add(&Permission{id: notificationsPermission}, false)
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
	switch {
	case !p.state().installed:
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
		g.nodes(g.hold(&Plugin{name: p.Name}).(*Plugin).needs())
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
