package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Plugin struct {
	elements
	name       string
	definition atomic.Pointer[plugins.Plugin]
	reach      atomic.Pointer[pluginReach]
	taken      atomic.Bool
	met
}

func (p *Plugin) Name() string     { return p.name }
func (p *Plugin) Named() said.Text { return said.T("its plugin " + p.name) }
func (p *Plugin) present() bool    { return p.definition.Load() != nil }

type pluginReach struct {
	of          *plugins.Plugin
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

func (p *Plugin) reading() *pluginReach {
	r := p.reach.Load()
	if r == nil || !same(r.of, p.definition.Load()) {
		return nil
	}
	return r
}

func reachKept(o *Plugin) bool {
	r := o.reading()
	return r != nil && r.unreachable == "" && (!r.signIn || !o.signedIn()) && time.Since(r.at) < reachedKept && r.builtAt == builtAt(*r.of)
}

func (p *Plugin) tryReaching(ctx context.Context, a *App, d dispatch.Due) (ownChange[*Plugin], error) {
	def := p.definition.Load()
	if def == nil || !byHand(d) && reachKept(p) {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, plugins.TrialTimeout)
	defer cancel()
	var list *sdk.ListToolsResult
	session, err := a.Plugins.Connect(ctx, p.name)
	if err == nil {
		list, err = session.ListTools(ctx, nil)
		_ = session.Close()
	}
	r := pluginReach{of: def, builtAt: builtAt(*def), at: time.Now()}
	read := func(p *Plugin) (bool, error) { return holds(&p.reach, r), nil }
	var reauth *mcp.NeedsReauthError
	switch {
	case ctx.Err() != nil:
		if last := p.reading(); last != nil {
			r = *last
		}
		r.couldnt, r.couldntAt = fmt.Sprintf("it didn't answer within %s", plugins.TrialTimeout), time.Now()
		return read, errors.New(r.couldnt)
	case err == nil:
		r.listed, r.offered = true, list.Tools
		r.tools, r.broken, r.warnings = plugins.Judge(list.Tools, a.Plugins.Managed(def.Spec))
	case errors.As(err, &reauth):
		r.signIn = true
	default:
		r.unreachable = words.Clip(err.Error(), words.LineCap)
	}
	return read, nil
}

func (p *Plugin) signedIn() bool {
	s := p.g.signIn(p.name)
	if s == nil {
		return false
	}
	r := s.state.Load()
	return r != nil && r.found && r.state.SignedIn
}

func (g *graph) signInRefused(plugin string) (stoppedBy string) {
	p := known(g, &Plugin{name: plugin})
	if p == nil || !p.present() {
		return ""
	}
	if err := g.loop.apply(&refusedSignIn{p}); err != nil {
		logf("%s: %v", p.name, err)
	}
	if stops, _ := whatStops(needsOf([]edge{{to: p}})); stops != nil {
		return stops.Key()
	}
	return ""
}

type refusedSignIn struct{ of *Plugin }

func (c *refusedSignIn) apply(*graph) (effect, error) {
	def := c.of.definition.Load()
	if holds(&c.of.reach, pluginReach{of: def, builtAt: builtAt(*def), at: time.Now(), signIn: true}) {
		return changed(c.of), nil
	}
	return effect{}, nil
}

func (p *Plugin) needsSignIn() bool {
	r := p.reading()
	return r != nil && r.signIn
}

func builtAt(found plugins.Plugin) string {
	if dir := found.Spec.Dir; dir != "" {
		if info, err := os.Stat(dir); err == nil {
			return info.ModTime().String()
		}
	}
	return ""
}

func (p *Plugin) needs() Dependencies {
	var ds Dependencies
	if def := p.definition.Load(); def != nil {
		ds = permissionsNeeded(def.Permissions)
	}
	ds.Add(&SignIn{name: p.name}, false)
	return ds
}

func (p *Plugin) Implies() []statustree.Node { return p.needs().nodes() }

func (p *Plugin) edges() []edge { return p.g.lookup(p.needs()) }

func (p *Plugin) Below() []statustree.Node { return below(p.edges()) }

func (p *Plugin) Verdict() statustree.Verdict {
	if !p.present() {
		return statustree.Verdict{Problems: []problem.Problem{{What: said.T("no installed plugin or server provides " + p.name), Severity: problem.Error, Blocks: true}}}
	}
	r := p.reading()
	switch {
	case r == nil:
	case r.signIn:
		return statustree.Verdict{Problems: []problem.Problem{blockingSetup(said.T("the plugin "+p.name+" isn't signed in"), SignInFix(p.name))}}
	case r.unreachable != "":
		return statustree.Verdict{Problems: []problem.Problem{{What: said.T("the plugin " + p.name + " can't be reached: " + r.unreachable), Severity: problem.Error}}}
	case len(r.broken) > 0:
		return statustree.Verdict{Problems: []problem.Problem{{What: said.T("the plugin " + p.name + "'s tools are broken: " + strings.Join(r.broken, "; ")), Severity: problem.Error}}}
	}
	return statustree.Verdict{}
}

func (*Plugin) called() string { return "plugin" }

func (p *Plugin) outcome() runstatus.Outcome {
	if p.needsSignIn() {
		return runstatus.OutcomeNeedsReauth
	}
	return ""
}

const pluginKey = "plugin:"

func (p *Plugin) Key() string { return pluginKey + p.Name() }
func (p *Plugin) describe(a *App, r *DependencyFacts) {
	v := p.view(a, dependents{})
	v.Dependencies = nil
	r.Plugin = &v
}

func promptDependencies(r prompts.Prompt) Dependencies {
	var ds Dependencies
	for _, s := range r.Servers {
		ds.Add(&Plugin{name: s}, false)
	}
	ds.Add(&backendNode{}, false)
	return append(ds, theAppsOwnTools.needs(r.Tools)...)
}

func PluginViewOf(p plugins.Plugin) PluginFacts {
	v := PluginFacts{Name: p.Name, Description: p.Spec.Description}
	switch {
	case config.Remote(p.Spec):
		v.Kind, v.Endpoint = "remote", p.Spec.URL
	case p.Spec.Command != "":
		v.Kind, v.Endpoint = "local", p.Spec.Command
	}
	return v
}

func (p *Plugin) view(a *App, users dependents) PluginFacts {
	var found plugins.Plugin
	if def := p.definition.Load(); def != nil {
		found = *def
	}
	v := PluginViewOf(found)
	v.Name, v.AccountOf, v.Dependents, v.Problems = p.name, found.AccountOf, users.on(p), problem.Reasons(statustree.Reaching(p))
	if r := p.reading(); r != nil {
		v.Tools, v.Warnings = r.tools, r.warnings
	}
	v.Dependencies = a.dependencyRows(needsBelow(p))
	return v
}

func (p *Plugin) checked(a *App, since time.Time) PluginChecked {
	c := PluginChecked{PluginFacts: p.view(a, dependents{})}
	r, own := p.reading(), p.Verdict().Problems
	switch {
	case !p.present():
		c.Problem = own[0].What
	case r != nil && !r.couldntAt.Before(since):
		c.Problem = said.T("its tools couldn't be read: " + r.couldnt)
	case r == nil || r.at.Before(since):
		c.Problem = said.T("its tools weren't read")
	case r.signIn:
		c.NeedsSignIn, c.Problem = true, said.T("not signed in: ", SignInFix(p.name))
	case len(own) > 0:
		c.Problem = own[0].What
	}
	return c
}

func (p *Plugin) Ready() bool { return p.taken.Load() }

func (p *Plugin) configured() *plugins.Plugin {
	is := p.g.config().read().plugins
	if i := slices.IndexFunc(is, func(d plugins.Plugin) bool { return d.Name == p.name }); i >= 0 {
		return &is[i]
	}
	return nil
}

func (p *Plugin) untaken() (string, bool) {
	c := p.g.config()
	return c.version(), c.Ready() && (!p.Ready() || !same(p.definition.Load(), p.configured()))
}

func takePlugin(context.Context, *App, dispatch.Due) (ownChange[*Plugin], error) {
	return func(p *Plugin) (bool, error) {
		p.definition.Store(p.configured())
		p.taken.Store(true)
		return true, nil
	}, nil
}

type pluginsAsked struct{ Names []string }

func (g *graph) readPlugins(ctx context.Context, names []string) (since time.Time) {
	since = time.Now()
	var checks []*Hook
	for _, name := range names {
		if p, ok := made(g, &Plugin{name: name}); ok {
			checks = append(checks, p.checker)
		}
	}
	_ = g.run(ctx, checks...)
	return since
}

func (c *Client) PluginViews(names ...string) ([]PluginFacts, error) {
	return answered[[]PluginFacts](c, &pluginsAsked{names})
}

func (q *pluginsAsked) answer(_ context.Context, g *graph) (any, error) {
	users := g.dependents()
	out := []PluginFacts{}
	for _, p := range installed[*Plugin](g) {
		if len(q.Names) == 0 || slices.Contains(q.Names, p.name) {
			out = append(out, p.view(g.app, users))
		}
	}
	return out, nil
}

func pluginsIn(is *configRead) []statustree.Node {
	out := make([]statustree.Node, len(is.plugins))
	for i, p := range is.plugins {
		out[i] = &Plugin{name: p.Name}
	}
	return out
}
