package engine

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type providerReading struct {
	of                api.Connection
	state             llm.State
	app               string
	able              llm.Able
	keyStored         bool
	signsItselfIn     bool
	statusLineMissing bool
	unreadSignIn      bool
}

func (n *providerNode) read(_ context.Context, a *App, j dispatch.Job) (ownChange[*providerNode], error) {
	def := n.definition.Load()
	if def == nil || !n.enabled() && !byHand(j) {
		return nil, nil
	}
	env := a.LLMEnv()
	env.Anew = byHand(j)
	b := backendOver(n.name, def.API, env)
	r := providerReading{of: def.API, state: llm.StateOf(b), app: b.App(), able: b.Able()}
	for _, key := range n.keysNow() {
		_, stored, err := secrets.Lookup(env.Secrets, key)
		r.keyStored, r.unreadSignIn = r.keyStored || stored, r.unreadSignIn || err != nil
	}
	if _, r.signsItselfIn = b.(llm.SignsItselfIn); r.signsItselfIn {
		r.unreadSignIn = r.state.SignIn == "" && !r.state.Problem.IsZero()
	}
	var err error
	if b.Usage().Kind() == usage.KindPlan {
		r.statusLineMissing, err = a.statusLineMissing()
	}
	return func(n *providerNode) error { return n.reading.holds(r) }, err
}

const (
	servedKept  = 5 * time.Minute
	servedAgain = 50 * time.Second
)

var whatItServes = func(ctx context.Context, on llm.ServesModels) llm.Served { return on.Served(ctx) }

func (n *providerNode) asksWhatItServes(ctx context.Context, a *App, j dispatch.Job) (ownChange[*providerNode], error) {
	def, r := n.definition.Load(), n.reading.Load()
	if def == nil || r == nil || r.state.SignIn != "" || !n.enabled() && !byHand(j) {
		return nil, nil
	}
	on, serves := backendOver(n.name, def.API, a.LLMEnv()).(llm.ServesModels)
	was, readFor, every := n.served.Load(), fmt.Sprint(def.API.URL), servedKept
	if was != nil && was.Value.Problem != "" {
		every = servedAgain
	}
	if !serves || !byHand(j) && !was.due(time.Now(), every, readFor) {
		return nil, nil
	}
	is := servedRead{whatItServes(ctx, on), readFor, time.Now()}
	return func(n *providerNode) error { return n.served.holds(is) }, nil
}

func (r *providerReading) isOf(def *providerDefinition) bool {
	return r != nil && def != nil && r.of == def.API
}

func (n *providerNode) dueChecks() (due []Hook) {
	def := n.definition.Load()
	if def == nil || !n.enabled() {
		return nil
	}
	if !n.reading.Load().isOf(def) {
		due = append(due, n.checker)
	}
	if was := n.served.Load(); was != nil && (was.For != def.API.URL || was.Value.NeedsKey) {
		due = append(due, n.asker)
	}
	if was := n.usage.Load(); was != nil && was.Value.by != n.usageAsked(def) {
		due = append(due, n.counter)
	}
	return due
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

type providerOffer struct {
	name string
	able llm.Able
}

func (r *providerReading) offers(name string) any {
	if r == nil || r.able == nil {
		return nil
	}
	return providerOffer{name, r.able}
}

type providerAndItsApp struct {
	name string
	used bool
}

func (p providerAndItsApp) Combined(offered []any) []problem.Problem {
	for _, o := range offered {
		if app, ok := o.(appOffer); ok && app.missing() && p.used {
			is := app.neededBy("the provider " + p.name)
			is.Quiet = true
			return []problem.Problem{is}
		}
	}
	return nil
}

func (n *providerNode) judged(is setProvider, r *providerReading, served *servedRead, read *stamped[measured], usedBy *pointers[string], hooks hooksGo) statustree.Verdict {
	used := len(usedBy.each()) > 0
	v := statustree.Verdict{NotTakenIn: !is.loaded, Offers: &statustree.Offer{}, Outcome: runstatus.OutcomeFailed}
	switch wrong := n.notLoadingAs(is.why, true); {
	case !is.loaded:
	case wrong != nil:
		wrong.What, wrong.Blocks = said.T("the provider "+n.name+" ", wrong.What), true
		v.Problems = []problem.Problem{*wrong}
	case is.def == nil || is.off:
	case !r.isOf(is.def):
		v.DueACheck = true
	default:
		if r.state.SignIn != "" {
			v.Outcome = runstatus.OutcomeNeedsReauth
		}
		v.Offers.Of, v.Combines = r.offers(n.name), providerAndItsApp{n.name, used}
		v.Problems = slices.Concat(n.connectionProblem(is.def, r, served), usageProblems(r, read))
	}
	v = hooks.shownIn(v)
	for i, p := range v.Problems {
		if p.Severity == problem.Error && !used {
			v.Problems[i].Severity = problem.Attention
		}
	}
	return v
}

func (n *providerNode) setFix(field, value string) said.Text {
	return said.T(said.Cmd("settings", "set", api.Setting(n.name, field), value))
}

func (r *providerReading) signInFix(name string) said.Text {
	if r.signsItselfIn && !product.Server() {
		return said.T(said.Cmd("auth", "login", name, "--browser"))
	}
	return SignInFix(name)
}

func (n *providerNode) connectionProblem(def *providerDefinition, r *providerReading, served *servedRead) []problem.Problem {
	to := def.API
	is := llm.Served{}
	if served != nil && served.For == to.URL {
		is = served.Value
	}
	switch server := (api.OpenAICompat{BaseURL: to.URL}); {
	case r.state.SignIn != "":
		return []problem.Problem{blockingSetup(r.state.Problem, r.signInFix(n.name))}
	case to.URL != "" && server.CheckURL() != nil:
		return []problem.Problem{blockingSetup(r.state.Problem, n.setFix(api.URLField, "<url>"))}
	case !r.state.Problem.IsZero():
		return []problem.Problem{blockingSetup(r.state.Problem, said.T("once that's done, check again: `", said.Cmd("providers", "check", n.name), "`, or disable it: `", said.Cmd("providers", "disable", n.name), "`"))}
	case to.URL == "":
	case is.NeedsKey:
		what := "needs an API key"
		if is.KeyRefused {
			what = "refuses its API key"
		}
		return []problem.Problem{blockingSetup(said.T("the server at "+server.Host()+" "+what), SignInFix(n.name))}
	case is.Problem != "" && r.app == "":
		fix, look, url := said.T("start the server there"), said.Cmd("providers", "check", n.name), n.setFix(api.URLField, "<url>")
		if !is.Unreachable {
			fix = said.T("see what the server there says")
		}
		return []problem.Problem{{What: said.T(is.Problem), Fix: said.T(fix, " and check again: `", look, "`, or correct its URL: `", url, "`"), Severity: problem.Error}}
	case api.Protocol(to.URL) == api.AnthropicProtocol:
	case to.Model == "":
		return []problem.Problem{{What: said.T("no model is chosen for " + n.name + ": it runs only the prompts that name one of its models"), Fix: n.setFix(api.ModelField, "<model>"), Severity: problem.Attention}}
	case is.Listed && !server.Serves(is.Models, to.Model):
		return []problem.Problem{{What: said.T(server.Host() + " doesn't have the model " + to.Model), Fix: n.setFix(api.ModelField, "<model>"), Severity: problem.Error}}
	}
	return nil
}

func (n *providerNode) broken() *problem.Problem {
	def, r := n.definition.Load(), n.reading.Load()
	if !r.isOf(def) {
		return nil
	}
	for _, p := range problem.Errors(n.connectionProblem(def, r, n.served.Load())) {
		p.On = n
		return &p
	}
	return nil
}

func usageProblems(r *providerReading, read *stamped[measured]) (out []problem.Problem) {
	if read == nil {
		return nil
	}
	u := read.Value.Report
	if u.CantRead && r.statusLineMissing {
		out = append(out, setupProblem(said.T("the plan's usage can't be read: "+u.ReadError), said.T("read it from the Claude Code status line instead: `", said.Cmd("usage", "statusline", "install"), "`"), problem.Attention))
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

func (n *providerNode) needsRunning(app line) bool {
	return n.isUsed() && n.hasLine(app)
}

func (n *providerNode) tendsItself(g *graph) {
	on := evaluating.Of1(&n.paused, func(p *pause) bool { return p == nil })
	g.check(n, does("check the provider "+n.name).shortly("check it"), n.read, every(time.Minute).onlyWhile(on))
	n.asker = g.sensor(n, does("ask what the provider "+n.name+" serves").shortly("ask what it serves"), n.asksWhatItServes, every(time.Minute).onlyWhile(on))
	n.counter = g.sensor(n, does("read how much of the provider "+n.name+" is used").shortly("read how much of it is used"), n.readsItsUsage, every(usageTicks).onlyWhile(on))
	g.controller(n, does("heed which automations use the provider "+n.name).shortly("heed which automations use it"), n.heedsWhatUsesIt, changeBelow(n, n.mayBeUsedBy), changeToIts(&appNode{}, whatExists))
}
