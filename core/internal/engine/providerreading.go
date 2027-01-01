package engine

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type providerReading struct {
	of                api.Connection
	state             llm.State
	app               string
	keyStored         bool
	statusLineMissing bool
	unreadSignIn      bool
}

func (n *providerNode) read(ctx context.Context, _ *App, by sequencer.Fired) (ownChange[*providerNode], error) {
	def := n.definition.Load()
	if def == nil || !n.enabled() && !readsAfresh(by) {
		return nil, nil
	}
	env := n.env()
	if !env.KnownCLI.StillStands(time.Now()) {
		env.KnownCLI = nil
	}
	env.KnownCLI = registry.Of(n.name, def.API, env).CLI()
	b := registry.Of(n.name, def.API, env)
	r := providerReading{of: def.API, app: b.App()}
	for _, key := range n.keysNow() {
		_, stored, err := secrets.Lookup(env.Secrets, key)
		r.keyStored, r.unreadSignIn = r.keyStored || stored, r.unreadSignIn || err != nil
	}
	signedOut := n.signedOut.Load()
	r.state = llm.StateOf(b, func(own llm.SignsItselfIn) said.Text {
		now, readFor := time.Now(), fmt.Sprint(env.KnownCLI.Path, env.KnownCLI.Version, r.keyStored)
		if readsAfresh(by) || !signedOut.readOf(readFor).IsZero() || signedOut.due(now, signedInStands, readFor) {
			signedOut = &stamped[said.Text]{own.SignedOut(ctx), readFor, now}
		}
		return signedOut.Value
	})
	if _, own := b.(llm.SignsItselfIn); own {
		r.unreadSignIn = r.state.SignIn == "" && !r.state.Problem.IsZero()
	}
	var err error
	if b.Usage().Kind() == usage.KindPlan {
		r.statusLineMissing, err = statusLineMissing(env)
	}
	return func(n *providerNode) error {
		n.cli.Store(env.KnownCLI)
		n.signedOut.Store(signedOut)
		return n.reading.holds(r)
	}, err
}

const signedInStands = 10 * time.Minute

const (
	servedKept  = 5 * time.Minute
	servedAgain = 50 * time.Second
)

var whatItServes = func(ctx context.Context, on llm.ServesModels, named ...string) llm.Served {
	return on.Served(ctx, named...)
}

func (n *providerNode) asksWhatItServes(ctx context.Context, _ *App, by sequencer.Fired) (ownChange[*providerNode], error) {
	def, r := n.definition.Load(), n.reading.Load()
	if def == nil || r == nil || r.state.SignIn != "" || !n.enabled() && !readsAfresh(by) {
		return nil, nil
	}
	on, serves := registry.Of(n.name, def.API, n.env()).(llm.ServesModels)
	was, readFor, every, named := n.served.Load(), def.API.URL, servedKept, n.modelsAskedOfIt(def)
	last := was.readOf(readFor)
	if last.Problem != "" {
		every = servedAgain
	}
	if !serves || !readsAfresh(by) && !was.due(time.Now(), every, readFor) && len(last.Unasked(named)) == 0 {
		return nil, nil
	}
	says := whatItServes(ctx, on, named...)
	if says.Unlisted != "" && last.Listed {
		says = last
	}
	is := servedRead{says, readFor, time.Now()}
	return func(n *providerNode) error { return n.served.holds(is) }, nil
}

type namesModels interface {
	thing
	modelOn(provider string) string
}

func (n *providerNode) modelsAskedOfIt(def *providerDefinition) (names []string) {
	if def.API.Model != "" {
		names = append(names, def.API.Model)
	}
	for x := range installed[namesModels](n.g) {
		if model := x.modelOn(n.name); model != "" && !slices.Contains(names, model) {
			names = append(names, model)
		}
	}
	return names
}

func (r *providerReading) isOf(def *providerDefinition) bool {
	return r != nil && def != nil && r.of == def.API
}

func (n *providerNode) needsAsking() bool {
	def, was := n.definition.Load(), n.served.Load()
	return def != nil && was != nil && (was.For != def.API.URL || was.Value.NeedsKey || len(was.Value.Unasked(n.modelsAskedOfIt(def))) > 0)
}

func (n *providerNode) needsCounting() bool {
	def, was := n.definition.Load(), n.usage.Load()
	return def != nil && was != nil && was.Value.by != n.usageAsked(def)
}

type setProvider struct {
	def    *providerDefinition
	why    *unloaded
	loaded bool
	off    bool
}

func howAProviderIsSet(def *providerDefinition, why *unloaded, taken *fileTaken, paused *pause) setProvider {
	return setProvider{def, why, taken != nil, paused != nil}
}

type providerAndItsApp struct{ name string }

func (p providerAndItsApp) Combined(offered []any) []problem.Problem {
	for _, o := range offered {
		if app, ok := o.(appOffer); ok && app.missing() {
			is := app.neededBy("the provider " + p.name)
			is.Quiet = true
			return []problem.Problem{is}
		}
	}
	return nil
}

func (n *providerNode) judged(is setProvider, r *providerReading, served *servedRead, read *stamped[measured], hooks hooksGo) statustree.Verdict {
	offers := offeredProvider{name: n.name, enabled: !is.off}
	v := statustree.Verdict{NotTakenIn: !is.loaded}
	switch wrong := n.notLoadingAs(is.why, true); {
	case !is.loaded || is.off:
	case wrong != nil:
		wrong.What, wrong.HidesBelow = said.T("the provider "+n.name+" ", wrong.What), true
		v.Problems = []problem.Problem{*wrong}
	case is.def == nil:
	case !r.isOf(is.def):
		v.DueACheck = true
	default:
		offers.runs, v.Combines = new(n.offering(is.def, served)), providerAndItsApp{n.name}
		v.Problems = slices.Concat(n.connectionProblem(is.def, r, served), usageProblems(r, read))
	}
	v.Offers = &statustree.Offer{Of: offers}
	return hooks.shownIn(v)
}

func (n *providerNode) setFix(field, value string) said.Text {
	return said.T(said.Cmd("settings", "set", settings.OfProvider(n.name, field), value))
}

func (n *providerNode) signsItselfIn(to api.Connection) bool {
	_, own := registry.Of(n.name, to, llm.Env{}).(llm.SignsItselfIn)
	return own
}

func (n *providerNode) signInFix(to api.Connection) said.Text {
	if n.signsItselfIn(to) && !product.Server() {
		return said.T(said.Cmd("auth", "login", n.name, "--browser"))
	}
	return SignInFix(n.name)
}

func (n *providerNode) connectionProblem(def *providerDefinition, r *providerReading, served *servedRead) []problem.Problem {
	to := def.API
	is, title := served.readOf(to.URL), ProviderTitle(n.name)
	addsKey := problem.Step{Title: "Add a key for " + title, Detail: "Nothing can run on it without one.", Button: "Add Key…"}
	switch server := (api.OpenAICompat{BaseURL: to.URL}); {
	case r.state.SignIn != "":
		step := addsKey
		if n.signsItselfIn(to) {
			step = problem.Step{Title: "Sign in to " + title, Detail: "Nothing can run on it until you do."}
		}
		return []problem.Problem{blockingSetup(r.state.Problem, n.signInFix(to), step)}
	case to.URL != "" && server.CheckURL() != nil:
		return []problem.Problem{blockingSetup(r.state.Problem, n.setFix(api.URLField, "<url>"),
			problem.Step{Title: "Correct the URL of " + title, Detail: words.Capitalize(r.state.Problem.String()) + "."})}
	case !r.state.Problem.IsZero():
		return []problem.Problem{blockingSetup(r.state.Problem, said.T("once that's done, check again: `", said.Cmd("providers", "check", n.name), "`, or disable it: `", said.Cmd("providers", "disable", n.name), "`"),
			problem.Step{Title: title + " isn't ready", Detail: words.Capitalize(llm.WithoutItsCommand(r.state.Problem)) + "."})}
	case to.URL == "":
	case is.NeedsKey:
		what := "needs an API key"
		if is.KeyRefused {
			what, addsKey.Title, addsKey.Detail = "refuses its API key", "Replace the key for "+title, "The server refuses the one it has."
		}
		return []problem.Problem{blockingSetup(said.T("the server at "+server.Host()+" "+what), SignInFix(n.name), addsKey)}
	case is.Problem != "" && r.app == "":
		fix, look, url := said.T("start the server there"), said.Cmd("providers", "check", n.name), n.setFix(api.URLField, "<url>")
		if !is.Unreachable {
			fix = said.T("see what the server there says")
		}
		return []problem.Problem{{What: said.T(is.Problem), Fix: said.T(fix, " and check again: `", look, "`, or correct its URL: `", url, "`"), Severity: problem.Error}}
	}
	return nil
}

func (n *providerNode) offering(def *providerDefinition, served *servedRead) providerOffer {
	return providerOffer{name: n.name, title: titleOf(n.name, def.API), to: def.API, served: served.readOf(def.API.URL)}
}

func (n *providerNode) knowsItHas(model string) bool {
	def := n.definition.Load()
	if def == nil {
		return true
	}
	if _, says := registry.Of(n.name, def.API, llm.Env{}).(llm.ServesModels); !says {
		return true
	}
	return n.offering(def, n.served.Load()).has(model)
}

func usageProblems(r *providerReading, read *stamped[measured]) (out []problem.Problem) {
	if read == nil {
		return nil
	}
	u := read.Value.Report
	if u.CantRead && r.statusLineMissing {
		out = append(out, setupProblem(said.T("the plan's usage can't be read: "+u.ReadError), said.T("read it from the Claude Code status line instead: `", said.Cmd("usage", "statusline", "install"), "`"), problem.Attention,
			problem.Step{Title: "Read the plan's usage from Claude Code", Detail: "Its usage can't be read: " + u.ReadError + "."}))
	}
	if u.Over {
		out = append(out, problem.Problem{What: said.T("scheduled runs don't start: " + u.Reason), Fix: said.T("they start again "+startsAgain(u)+", or once you raise the limit: `", said.Cmd("settings", "set", u.Raise, "<value>"), "`"), Severity: problem.Attention})
	}
	return out
}

func startsAgain(u usage.Report) string {
	if at := u.FreeAgain(); !at.IsZero() {
		return at.Local().Format("Mon 15:04")
	}
	return "as its spend leaves the window"
}

func (*providerNode) called() string { return "provider" }

func (n *providerNode) Named() said.Text { return said.T("the provider " + n.name) }

func (n *providerNode) enabled() bool { return n.paused.Load() == nil }

func (n *providerNode) tendsItself(g *graph) {
	on := evaluating.Of1(&n.paused, func(p *pause) bool { return p == nil })
	whileOn(local(g.check(n, does("check the provider "+n.name).shortly("check it"), n.read, every(time.Minute).onlyWhile(on))),
		usesAnotherPath.about(theAppsKey).bringing(func(occurrence.Observed) bool { return n.missesItsCLI() }))
	g.sensor(n, does("ask what the provider "+n.name+" serves").shortly("ask what it serves"), n.asksWhatItServes, every(time.Minute).onlyWhile(on)).outdatedWhile(n.needsAsking).alsoHears(theModels.about(n.Key()))
	n.usageReader = g.sensor(n, does("read how much of the provider "+n.name+" is used").shortly("read how much of it is used"), n.readsItsUsage, every(usageTicks).onlyWhile(on)).outdatedWhile(n.needsCounting).alsoHears(theUsage.about(n.Key()))
}

func statusLineMissing(e llm.Env) (bool, error) {
	format, err := claudecode.StatusLine(e)
	if err != nil {
		return false, nil
	}
	installed, err := statusline.Installed(format)
	return err == nil && !installed, err
}
