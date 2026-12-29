package engine

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type backendNode struct {
	leafOfTheApp
	tending
	reading       value[backendReading]
	outdated      value[bool]
	cli           value[stamped[backendCLI]]
	usage         value[stamped[measured]]
	seen          namedValue[usage.Windows]
	hitUnrecorded namedValue[usage.Windows]
	spent         value[archive.Archive[spend]]
	unspent       unsaved
	counter       *Sensor
	used          *evaluating.Output[*AsOf[usage.Report]]
}

func (g *graph) backend() *backendNode { return known(g, &backendNode{}) }

func (*backendNode) Name() string   { return theBackend }
func (*backendNode) called() string { return "LLM" }

func (n *backendNode) saysWhatsUsed(g *graph) {
	n.used = g.evaluator(n, "how much is used", evaluating.Of2(&n.usage, g.theApp().today, func(read *stamped[measured], day time.Time) *AsOf[usage.Report] {
		if read == nil {
			return nil
		}
		return asOf(read.Value.Report, day)
	}))
	g.letsFollow(askUsage, n, n.used, allOfIt)
}

func (n *backendNode) described(is *backendReading) (r DependencyFacts) {
	if is != nil && is.state.Name != "" {
		r.Called, r.Name = n.Name(), is.state.Name
	}
	return r
}

type backendReading struct {
	state             llm.State
	settings, reads   []string
	app               string
	readFor           []any
	able              llm.Able
	chosen            bool
	err               error
	statusLineMissing bool
}

type backendCLI struct {
	is      *llm.InstalledCLI
	missing bool
}

const cliVersionEvery = time.Hour

func (g *graph) backendsCLIIsMissing() evaluating.Input[bool] {
	return evaluating.State(partOf((&backendNode{}).Key(), "cli"), func() bool {
		b := g.backend()
		if b == nil {
			return false
		}
		read := b.cli.Load()
		return read != nil && read.Value.missing
	})
}

func (n *backendNode) knownCLI() *llm.InstalledCLI {
	if read := n.cli.Load(); read != nil {
		return read.Value.is
	}
	return nil
}

func (n *backendNode) withItsCLI(env llm.Env, now time.Time) (llm.Env, stamped[backendCLI]) {
	read := n.cli.Load()
	if read.due(now, cliVersionEvery, "") || env.KnownCLI != nil && env.KnownCLI.Unread != "" {
		env.KnownCLI, read = nil, &stamped[backendCLI]{At: now}
	}
	b, err := registry.Select(env)
	if err != nil {
		return env, *read
	}
	at := read.At
	is, missing := b.CLI()
	if is != env.KnownCLI {
		at = now
	}
	env.KnownCLI = is
	return env, stamped[backendCLI]{Value: backendCLI{is, missing}, At: at}
}

func readBackend(_ context.Context, a *App, _ dispatch.Job) (ownChange[*backendNode], error) {
	r, asked := backendReading{}, a.Settings()
	env, cli := a.graph.backend().withItsCLI(a.LLMEnv(), time.Now())
	b, err := registry.Select(env)
	if err == nil {
		r.state, r.settings, r.able = llm.StateOf(b), b.Info().Settings, b.Able()
		r.reads, r.app = slices.Concat(r.settings, b.Info().Optional), b.App()
		r.chosen, err = a.backendChosen()
	}
	r.err, r.readFor = err, chosenIn(asked, r.reads)
	if b != nil {
		r.statusLineMissing, err = statusLineMissing(b, env)
	}
	return func(n *backendNode) error {
		return errors.Join(n.cli.holds(cli), n.reading.holds(r), n.isAwaited())
	}, err
}

func (n *backendNode) heedsSettings(context.Context, *App, tryAgain) (ownChange[*backendNode], error) {
	if n.reading.Load() == nil || (n.outdated.Load() != nil) == n.awaitsReading() {
		return nil, nil
	}
	return func(n *backendNode) error { return n.isAwaited() }, nil
}

func (n *backendNode) isAwaited() error {
	if !n.awaitsReading() {
		n.outdated.Store(nil)
		return nil
	}
	return n.outdated.holds(true)
}

func (n *backendNode) needs() (out Dependencies) {
	if r := n.reading.Load(); r != nil && r.app != "" {
		out.Add(appKey+r.app, false)
	}
	return out
}

func (n *backendNode) Implies() (says desired.Says) {
	for _, x := range n.g.app.signInsOfBackends() {
		says.Implies = append(says.Implies, signInKey+x.Name)
	}
	return says.Needing(n.needs()...)
}

func (n *backendNode) Named() said.Text { return said.T("the model backend") }

func (n *backendNode) keepsOpen(e *ExternalApp) bool { return hasBelow(n, line{e, false}) }

type backendAndItsApp struct{}

func (backendAndItsApp) Combined(offered []any) []problem.Problem {
	for _, o := range offered {
		if app, ok := o.(appOffer); ok && app.missing() {
			p := app.neededBy("the model backend")
			p.Quiet = true
			return []problem.Problem{p}
		}
	}
	return nil
}

func chosenIn(vals settings.Values, keys []string) []any {
	chosen := []any{vals.Value("llm.backend")}
	for _, key := range keys {
		chosen = append(chosen, vals.Value(key))
	}
	return chosen
}

func (n *backendNode) awaitsReading() bool {
	r := n.reading.Load()
	return r == nil || !evaluating.Same(r.readFor, chosenIn(n.g.app.Settings(), r.reads))
}

func (n *backendNode) dueChecks() (due []Hook) {
	if n.awaitsReading() {
		due = append(due, n.checker)
	}
	if n.measuredByOldSettings() {
		due = append(due, n.counter)
	}
	return due
}

type usageAsked struct {
	backend string
	percent float64
	budgets usage.Budgets
}

func usageAskedIn(vals settings.Values) (usageAsked, error) {
	window, err := vals.Duration("llm.budget.window")
	return usageAsked{vals.String("llm.backend"), vals.Float("llm.usage-limit"),
		usage.Budgets{Window: window, WindowUSD: vals.Float("llm.budget.window-usd"), WeeklyUSD: vals.Float("llm.budget.weekly-usd")}}, err
}

type measured struct {
	usage.Measured
	by usageAsked
}

func (n *backendNode) measuredByOldSettings() bool {
	read := n.usage.Load()
	asked, err := usageAskedIn(n.g.app.Settings())
	return read != nil && err == nil && read.Value.by != asked
}

type BackendState struct {
	llm.State
	Chosen bool
}

type backendOffer struct {
	name string
	able llm.Able
}

func (b *backendReading) offers() any {
	if b != nil && b.able != nil {
		return backendOffer{b.state.Name, b.able}
	}
	return nil
}

func (b *backendReading) choose() said.Text {
	t := said.T("choose the backend: `", said.Cmd("settings", "set", "llm.backend", "<backend>"), "`")
	for _, key := range b.settings {
		t = said.T(t, ", `", said.Cmd("settings", "set", key, "<value>"), "`")
	}
	return t
}

func backendJudged(b *backendReading, outdated *bool, read *stamped[measured], unspent *string, hooks hooksGo) statustree.Verdict {
	var out []problem.Problem
	v := statustree.Verdict{DueACheck: b == nil || outdated != nil, Outcome: runstatus.OutcomeFailed, Offers: &statustree.Offer{Of: b.offers()}, Combines: backendAndItsApp{}}
	if b != nil && b.state.SignIn != "" {
		v.Outcome = runstatus.OutcomeNeedsReauth
	}
	switch {
	case v.DueACheck:
	case b.err != nil:
		out = append(out, blockingSetup(said.TextOf(b.err), said.Text{}))
	case !b.state.Problem.IsZero():
		fix := b.choose()
		if b.state.SignIn != "" {
			fix = said.T("sign in: `", said.Cmd("auth", "login", b.state.SignIn), "`; or ", fix)
		}
		out = append(out, blockingSetup(b.state.Status(), fix))
	case !b.chosen:
		out = append(out, setupProblem(said.T("no model backend is chosen yet: prompts run with the default, "+b.state.Name), b.choose(), problem.Attention))
	}
	var u *usage.Report
	if read != nil {
		u = &read.Value.Report
	}
	if u != nil && u.CantRead && b != nil && b.statusLineMissing {
		out = append(out, setupProblem(said.T("the plan's usage can't be read: "+u.ReadError), said.T("read it from the Claude Code status line instead: `", said.Cmd("usage", "statusline", "install"), "`"), problem.Attention))
	}
	if u != nil && u.Over {
		out = append(out, problem.Problem{What: said.T("scheduled runs don't start: " + u.Reason), Fix: said.T(u.Fix), Severity: problem.Attention})
	}
	v.Problems = slices.Concat(out, notSaved(unspent, "what runs cost can't be saved, so the budget forgets it when the daemon stops"))
	return hooks.shownIn(v)
}

func blockingSetup(what, fix said.Text) problem.Problem {
	p := setupProblem(what, fix, problem.Error)
	p.Blocks = true
	return p
}

func (n *backendNode) overBudget() string {
	if read := n.usage.Load(); read != nil && read.Value.Over {
		return read.Value.Reason
	}
	return ""
}

type spend struct {
	ID string `json:"id,omitempty"`
	usage.Run
	Backend string `json:"backend"`
}

func (s spend) Filed() (string, time.Time) { return s.ID, s.StartedAt }
func (s spend) FiledAs(id string) spend    { s.ID = id; return s }

func spentOn(e *history.Entry) *spend {
	if r := e.Result; costMoney(e) {
		return &spend{Run: usage.Run{StartedAt: e.StartedAt, CostUSD: r.CostUSD}, Backend: cmp.Or(r.Backend, e.Backend)}
	}
	return nil
}

var weekOfSpend = archive.Keep[spend]{Within: usage.Week}

func (n *backendNode) joined(g *graph) {
	n.tending.joined(g)
	spent, err := archive.Open(g.app.Layout.Spent(), weekOfSpend)
	if err != nil {
		logf("the week's spend can't all be read: %v", err)
	}
	n.spent.Store(spent)
	g.tells(n, "what runs cost", spent, whoeverNamesIt)
}

func (n *backendNode) spends() *archive.Archive[spend] { return n.spent.Load() }

func (n *backendNode) eachRun(do func(*history.Entry)) {
	for h := range all[*runHistory](n.g) {
		h.runs.EachKept(do)
		for _, e := range h.itsRuns() {
			do(e)
		}
	}
}

func (n *backendNode) uncounted() (more []spend) {
	counted := n.spending()
	n.eachRun(func(e *history.Entry) {
		s := spentOn(e)
		if s != nil && time.Since(s.StartedAt) < usage.Week && !slices.ContainsFunc(counted, s.isFor) && !slices.ContainsFunc(more, s.isFor) {
			more = append(more, *s)
		}
	})
	return more
}

func (n *backendNode) plan() (p usage.Plan) {
	if read := n.usage.Load(); read != nil {
		p = read.Value.Plan
	}
	return p
}

func (n *backendNode) limitsHit() usage.Windows {
	hit := orNone(n.hitUnrecorded.Load())
	n.eachRun(func(e *history.Entry) {
		if e.PlanLimit != nil && e.FinishedAt != nil {
			hit = hit.OrLater(e.PlanLimit.Windows(*e.FinishedAt))
		}
	})
	return hit
}

func (s spend) isFor(as spend) bool {
	return s.StartedAt.Equal(as.StartedAt) && s.CostUSD == as.CostUSD && s.Backend == as.Backend
}

func (n *backendNode) countsWhatRunsCost(context.Context, *App, tryAgain) (ownChange[*backendNode], error) {
	if len(n.uncounted()) == 0 {
		return nil, nil
	}
	return func(n *backendNode) error {
		for _, s := range n.uncounted() {
			_, err := n.spends().Append(s)
			n.unspent.saved("what a run cost", err)
		}
		return nil
	}, nil
}

func (n *backendNode) spending() []spend { return n.spends().Kept() }

func (n *backendNode) Key() string { return n.Name() }
