package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Plugin struct {
	installedWith[pluginDefinition, *pluginDefinition]
	reach value[pluginReach]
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

func (p *Plugin) runs() plugins.Plugin {
	it := plugins.Plugin{Name: p.name}
	if def := p.definedAs(); def != nil {
		it = def.Plugin()
	}
	it.Stopped = p.stopped()
	return it
}

func (p *Plugin) unusable() *problem.Problem {
	return evaluating.Now(p.file).unusable
}

func (p *Plugin) stopped() said.Text {
	if wrong := p.unusable(); wrong != nil {
		return said.TextOf(unusable(p, *wrong).Err())
	}
	return said.Text{}
}

func (g *graph) pluginsListed() []plugins.Plugin {
	var out []plugins.Plugin
	for p := range installed[*Plugin](g) {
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
	outdated    bool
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

func (p *Plugin) reading() *pluginReach { return p.reach.Load().readFor(p.definition.Load()) }

func (r *pluginReach) readFor(def *pluginDefinition) *pluginReach {
	if r == nil || !evaluating.Same(r.of, def) {
		return nil
	}
	return r
}

func reachKept(o *Plugin) bool {
	r := o.reading()
	return r != nil && r.unreachable == "" && (!r.signIn || !o.signedIn()) && time.Since(r.at) < reachedKept && r.builtAt == builtAt(r.ran) && evaluating.Same(r.ran, o.runs())
}

func (p *Plugin) tryReaching(ctx context.Context, a *App, by sequencer.Fired) (ownChange[*Plugin], error) {
	def := p.definition.Load()
	if def == nil || p.unusable() != nil || !by.ByHand && reachKept(p) {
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
	read := func(p *Plugin) error { return p.reach.holds(r) }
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

func (p *Plugin) dueChecks() []Hook {
	if p.needsSignIn() && p.signedIn() {
		return []Hook{p.checker}
	}
	return nil
}

func (p *Plugin) heedsSignIn(context.Context, *App, tryAgain) (ownChange[*Plugin], error) {
	signedIn, r := p.signedIn(), p.reading()
	if r == nil || !r.signIn || r.outdated == signedIn {
		return nil, nil
	}
	return func(p *Plugin) error {
		is := *p.reach.Load()
		is.outdated = signedIn
		return p.reach.holds(is)
	}, nil
}

func (p *Plugin) signedIn() bool {
	s := lineTo[*SignIn](p)
	if s == nil {
		return false
	}
	r := s.state.Load()
	return r != nil && r.found && r.state.SignedIn
}

func (g *graph) refusedBy(ctx context.Context, plugin string) (stoppedBy string) {
	p := g.pluginNamed(plugin)
	if p == nil || !p.present() {
		return ""
	}
	s := lineTo[*SignIn](p)
	if s == nil {
		return ""
	}
	_ = g.run(ctx, s.checker)
	if stops := statustree.DeepestRed(statusNow(p)); stops != nil {
		return stops.Of.Key()
	}
	return ""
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
	ds := whatAPluginNeeds(p.runs())
	ds.Add(signInKey+p.name, false)
	return ds
}

func whatAPluginNeeds(is plugins.Plugin) Dependencies {
	ds := permissionsNeeded(is.Permissions)
	for _, name := range is.Datasets {
		ds.Add(datasetKey+name, false)
	}
	return ds
}

func (p *Plugin) standsOn() []string {
	if def := p.definedAs(); def != nil && def.AccountOf != "" {
		return []string{Plugins.key(def.AccountOf)}
	}
	return nil
}

func (p *Plugin) Implies() desired.Says { return itself(p, false).Needing(p.needs()...) }

func (p *Plugin) judged(file fileSays[pluginDefinition], reach *pluginReach, hooks hooksGo) statustree.Verdict {
	v, r := file.judgedOf(p), reach.readFor(file.def)
	v.DueACheck, v.Offers = r != nil && r.outdated, &statustree.Offer{Of: p.offers(r)}
	switch {
	case v.NotTakenIn, file.unusable != nil, r == nil, r.outdated:
	case r.signIn:
		v.Problems = []problem.Problem{blockingSetup(said.T("the plugin "+p.name+" isn't signed in"), SignInFix(p.name),
			problem.Step{Title: "Sign in to " + p.name, Detail: "Its tools can't be used until you do."})}
	case r.unreachable != "":
		v.Problems = []problem.Problem{{What: said.T("the plugin " + p.name + " can't be reached: " + r.unreachable), Severity: problem.Error}}
	case len(r.broken) > 0:
		v.Problems = []problem.Problem{{What: said.T("the plugin " + p.name + "'s tools are broken: " + strings.Join(r.broken, "; ")), Severity: problem.Error}}
	}
	return hooks.shownIn(v)
}

func (*Plugin) called() string { return "plugin" }

const pluginKey = "plugin:"

func (p *Plugin) Key() string { return pluginKey + p.Name() }

func promptDependencies(r prompts.Prompt) Dependencies {
	var ds Dependencies
	for _, s := range r.Servers {
		ds.Add(Plugins.key(s), false)
	}
	return append(ds, theAppsOwnTools.needs(r.Tools)...)
}

func (p *Plugin) described(is *statustree.Status, file fileSays[pluginDefinition], reach *pluginReach) DependencyFacts {
	it := plugins.Plugin{Name: p.name}
	if file.def != nil {
		it = file.def.Plugin()
	}
	v := PluginFacts{Name: p.name, AccountOf: it.AccountOf, Problems: problem.Reasons(statustree.Reaching(is))}
	switch {
	case it.Spec.URL != "":
		v.Kind, v.Endpoint = "remote", it.Spec.URL
	case it.Spec.Command != "":
		v.Kind, v.Endpoint, v.Args, v.Files = "local", it.Spec.Command, it.Spec.Args, it.Files
	}
	v.Secrets = plugins.SecretKeys(it.Spec)
	if file.def != nil {
		v.FileFacts, v.Trusted, v.Changes = fileFacts(file.def.File), file.unusable == nil, file.changes
	}
	if r := reach.readFor(file.def); r != nil {
		v.Tools, v.Warnings = r.tools, r.warnings
	}
	return DependencyFacts{Plugin: &v}
}

func (p *Plugin) view(users dependents) PluginFacts {
	v := *whatItSays(p).Plugin
	v.Dependencies, v.Dependents = dependencyRows(evaluating.Now(needsOfIts(p)), statustree.Untrusted(statusNow(p).Below...)...), users.on(p)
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
	return set.KeysOf(x, true)
}

func (p *Plugin) checked(since time.Time) PluginChecked {
	c := PluginChecked{PluginFacts: p.view(dependents{})}
	r, own := p.reading(), verdictNow(p).Problems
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
	var checks []Hook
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
	for p := range installed[*Plugin](g) {
		if len(q.Names) == 0 || slices.Contains(q.Names, p.name) {
			out = append(out, p.view(users))
		}
	}
	return out, nil
}

type pluginOffer struct {
	name  string
	tools []*sdk.Tool
}

func (p *Plugin) offers(r *pluginReach) any {
	if r != nil && r.listed {
		return pluginOffer{p.name, r.offered}
	}
	return nil
}
