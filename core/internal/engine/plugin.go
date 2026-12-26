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

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Plugin struct {
	installedWith[pluginDefinition, *pluginDefinition]
	reach atomic.Pointer[pluginReach]
	met
}

func newPlugin(name string) *Plugin {
	p := &Plugin{}
	p.store, p.name = Plugins, name
	return p
}

func (p *Plugin) Named() said.Text { return said.T("its plugin " + p.name) }

func (g *graph) pluginNamed(name string) *Plugin { return known(g, newPlugin(name)) }

func (p *Plugin) definedAs() *plugins.Definition {
	if p != nil {
		if def := p.definition.Load(); def != nil {
			return &def.Definition
		}
	}
	return nil
}

func (p *Plugin) accountOf() *Plugin {
	if def := p.definition.Load(); def != nil && def.AccountOf != "" {
		return p.g.pluginNamed(def.AccountOf)
	}
	return nil
}

func (p *Plugin) trustedAlong() []UserDefined {
	if of := p.accountOf(); of != nil {
		return []UserDefined{of}
	}
	return nil
}

func (p *Plugin) accountsPlugin() string {
	if def := p.definition.Load(); def != nil && def.AccountOf != "" {
		return Plugins.key(def.AccountOf)
	}
	return ""
}

func (p *Plugin) runs() plugins.Plugin {
	def := p.definedAs()
	if def == nil {
		return plugins.Plugin{Name: p.name}
	}
	of := p.accountOf()
	it, err := def.Plugin(of.definedAs())
	if err != nil {
		it = plugins.Plugin{Name: p.name, AccountOf: def.AccountOf, Stopped: said.TextOf(err)}
	} else if of != nil {
		it.Stopped = of.stopped()
	}
	if own := p.stopped(); !own.IsZero() {
		it.Stopped = own
	}
	return it
}

func (p *Plugin) unusable() *problem.Problem {
	def := p.definition.Load()
	if wrong := p.notLoading(def != nil); wrong != nil {
		return wrong
	}
	return p.reviewOf(def).Problem
}

func (p *Plugin) stopped() said.Text {
	if wrong := p.unusable(); wrong != nil {
		return said.TextOf(blocks(p, *wrong).Err())
	}
	return said.Text{}
}

func (g *graph) pluginsListed() []plugins.Plugin {
	var out []plugins.Plugin
	for _, p := range installed[*Plugin](g) {
		out = append(out, p.runs())
	}
	return out
}

type pluginReach struct {
	of          *pluginDefinition
	ran         plugins.Plugin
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
	return r != nil && r.unreachable == "" && (!r.signIn || !o.signedIn()) && time.Since(r.at) < reachedKept && r.builtAt == builtAt(r.ran) && same(r.ran, o.runs())
}

func (p *Plugin) tryReaching(ctx context.Context, a *App, d dispatch.Due) (ownChange[*Plugin], error) {
	def := p.definition.Load()
	if def == nil || p.unusable() != nil || !byHand(d) && reachKept(p) {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, plugins.TrialTimeout)
	defer cancel()
	ran := p.runs()
	var list *sdk.ListToolsResult
	session, err := a.Plugins.Connect(ctx, p.name)
	if err == nil {
		list, err = session.ListTools(ctx, nil)
		_ = session.Close()
	}
	r := pluginReach{of: def, ran: ran, builtAt: builtAt(ran), at: time.Now()}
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
		r.tools, r.broken, r.warnings = plugins.Judge(list.Tools, ran.HasItsOwnCode())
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
	p := g.pluginNamed(plugin)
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
	def, ran := c.of.definition.Load(), c.of.runs()
	if def == nil {
		return effect{}, nil
	}
	if holds(&c.of.reach, pluginReach{of: def, ran: ran, builtAt: builtAt(ran), at: time.Now(), signIn: true}) {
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
	ds := permissionsNeeded(p.runs().Permissions)
	ds.Add(&SignIn{name: p.name}, false)
	return ds
}

func (p *Plugin) Implies() []statustree.Node { return holdsItself(p, false, p.needs()) }

func (p *Plugin) edges() []edge { return p.g.lookup(p.needs()) }

func (p *Plugin) Below() []statustree.Node { return below(p.edges()) }

func (p *Plugin) Verdict() statustree.Verdict {
	if wrong := p.unusable(); wrong != nil {
		return statustree.Verdict{Problems: []problem.Problem{blocks(p, *wrong)}}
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
		ds.Add(newPlugin(s), false)
	}
	ds.Add(&backendNode{}, false)
	return append(ds, theAppsOwnTools.needs(r.Tools)...)
}

func (p *Plugin) view(a *App, users dependents) PluginFacts {
	it := p.runs()
	v := PluginFacts{Name: p.name, AccountOf: it.AccountOf, Dependents: users.on(p), Problems: problem.Reasons(statustree.Reaching(p))}
	switch {
	case it.Spec.URL != "":
		v.Kind, v.Endpoint = "remote", it.Spec.URL
	case it.Spec.Command != "":
		v.Kind, v.Endpoint, v.Args, v.Files = "local", it.Spec.Command, it.Spec.Args, it.Files
	}
	v.Secrets = plugins.SecretKeys(it.Spec)
	if def := p.definition.Load(); def != nil {
		rv := p.reviewOf(def)
		v.FileFacts, v.Trusted, v.Changes = fileFacts(def.File), rv.Problem == nil, rv.Changes
	}
	if r := p.reading(); r != nil {
		v.Tools, v.Warnings = r.tools, r.warnings
	}
	v.Dependencies = a.dependencyRows(needsBelow(p))
	return v
}

type savedPlugin struct{ savedInstallation }

func (p *Plugin) saved() any {
	if v := p.kept(); !v.empty() {
		return savedPlugin{v}
	}
	return nil
}

func (p *Plugin) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedPlugin](states, key)
	p.keep(v.savedInstallation)
	return err
}

func (*Plugin) dropLogs() error { return nil }

func (p *Plugin) ownSecrets() []string {
	set := p.g.app.signIns()
	if x, ok := set.Find(p.name); ok && p.present() {
		return set.KeysOf(x, x.AccountOf != "")
	}
	rec := p.trusted.Load()
	if rec == nil || rec.Plugin == nil {
		return nil
	}
	x := signin.SignIn{Name: p.name, OAuth: true}
	for _, key := range rec.Plugin.Secrets {
		x.Secrets = append(x.Secrets, signin.Secret{Key: key})
	}
	if of := p.g.pluginNamed(rec.Plugin.AccountOf).definedAs(); of != nil {
		for _, key := range plugins.StoredKeys(plugins.AccountSpec(p.name, of.Spec)) {
			x.Secrets = append(x.Secrets, signin.Secret{Key: key})
		}
	}
	return set.KeysOf(x, true)
}

func (p *Plugin) checked(a *App, since time.Time) PluginChecked {
	c := PluginChecked{PluginFacts: p.view(a, dependents{})}
	r, own := p.reading(), p.Verdict().Problems
	switch {
	case p.unusable() != nil:
		c.Problem = p.stopped()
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

type pluginsAsked struct{ Names []string }

func (g *graph) readPlugins(ctx context.Context, names []string) (since time.Time) {
	since = time.Now()
	var checks []*Hook
	for _, name := range names {
		if p := g.pluginNamed(name); p != nil {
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
