package engine

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type backendNode struct {
	leafOfTheApp
	tending
	met
	reading value[backendReading]
	usage   value[stamped[usage.Report]]
	spent   value[archive.Archive[spend]]
	unspent unsaved
	counter *Sensor
}

func (g *graph) backend() *backendNode { return known(g, &backendNode{}) }

func (*backendNode) Name() string   { return "backend" }
func (*backendNode) called() string { return "LLM" }

func (n *backendNode) describe(_ *App, r *DependencyFacts) {
	if is := n.reading.Load(); is != nil && is.state.Name != "" {
		r.Called, r.Name = n.Name(), is.state.Name
	}
}

func (n *backendNode) outcome() runstatus.Outcome {
	if r := n.reading.Load(); r != nil && r.state.SignIn != "" {
		return runstatus.OutcomeNeedsReauth
	}
	return runstatus.OutcomeFailed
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

func readBackend(_ context.Context, a *App, _ dispatch.Job) (ownChange[*backendNode], error) {
	r, asked := backendReading{}, a.Settings()
	b, err := a.Backend()
	if err == nil {
		r.state, r.settings, r.able = llm.StateOf(b), b.Info().Settings, b.Able()
		r.reads = slices.Concat(r.settings, b.Info().Optional)
		if key := b.Info().AppSetting; key != "" {
			r.reads, r.app = append(r.reads, key), asked.String(key)
		}
		r.chosen, err = a.backendChosen()
	}
	r.err, r.readFor = err, chosenIn(asked, r.reads)
	r.statusLineMissing, err = a.statusLineMissing()
	return func(n *backendNode) error { return n.reading.holds(r) }, err
}

func (n *backendNode) needs() (out Dependencies) {
	if r := n.reading.Load(); r != nil && r.app != "" {
		out.Add(newExternalApp(r.app), false)
	}
	return out
}

func (n *backendNode) edges() []edge { return n.g.lookup(n.needs()) }

func (n *backendNode) Below() []statustree.Node { return below(n.edges()) }

func (n *backendNode) Named() said.Text { return said.T("the model backend") }

func (n *backendNode) needsRunning(app string) bool {
	r := n.reading.Load()
	return r != nil && r.app == app
}

func (n *backendNode) keepsOpen(e *ExternalApp) bool { return n.needsRunning(e.name) }

func (n *backendNode) Combined(offered []any) []problem.Problem {
	for _, o := range offered {
		if app, ok := o.(appOffer); ok && app.closed && len(app.heldBy) == 0 {
			return []problem.Problem{{What: said.T("the model backend needs the app " + app.name + " running, and it isn't"),
				Fix: said.T(said.Cmd("apps", "open", app.name)), Severity: problem.Error, Quiet: true}}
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

func (n *backendNode) DueACheck() bool {
	r := n.reading.Load()
	return r == nil || !same(r.readFor, chosenIn(n.g.app.Settings(), r.reads))
}

type BackendState struct {
	llm.State
	Chosen bool
}

type backendOffer struct {
	name string
	able llm.Able
}

func (n *backendNode) Offers() any {
	if r := n.reading.Load(); r != nil && r.able != nil {
		return backendOffer{r.state.Name, r.able}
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

func (n *backendNode) Verdict() statustree.Verdict {
	var out []problem.Problem
	b := n.reading.Load()
	switch {
	case n.DueACheck():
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
	if read := n.usage.Load(); read != nil {
		u = &read.Value
	}
	if u != nil && u.CantRead && b != nil && b.statusLineMissing {
		out = append(out, setupProblem(said.T("the plan's usage can't be read: "+u.ReadError), said.T("read it from the Claude Code status line instead: `", said.Cmd("usage", "statusline", "install"), "`"), problem.Attention))
	}
	if u != nil && u.Over {
		out = append(out, problem.Problem{What: said.T("scheduled runs don't start: " + u.Reason), Fix: said.T(u.Fix), Severity: problem.Attention})
	}
	return statustree.Verdict{Problems: append(out, n.unspent.problems("what runs cost can't be saved, so the budget forgets it when the daemon stops")...)}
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

func spentOn(e history.Entry) *spend {
	if r := e.Result; r != nil && r.CostUSD > 0 {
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
	g.tells(n, spent, theStatusOnly)
}

func (n *backendNode) spends() *archive.Archive[spend] { return n.spent.Load() }

func (n *backendNode) spend(s spend) {
	_, err := n.spends().Append(s)
	n.unspent.saved("what a run cost", err)
}

func (n *backendNode) spending() []spend { return n.spends().Kept() }

func (n *backendNode) Key() string { return n.Name() }
