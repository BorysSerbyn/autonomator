package engine

import (
	"cmp"
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type backendNode struct {
	leafOfTheApp
	elements
	a       *App
	reading atomic.Pointer[backendReading]
	usage   atomic.Pointer[stamped[usage.Report]]
	spent   atomic.Pointer[archive.Archive[spend]]
	unspent unsaved
	checker *Hook
	counter *Hook
}

func (g *graph) backend() *backendNode {
	n, _ := known(g, &backendNode{})
	return n
}

func (*backendNode) Name() string { return "backend" }

type backendReading struct {
	state             llm.State
	settings          []string
	chosen            bool
	err               error
	statusLineMissing bool
}

func readBackend(_ context.Context, a *App, _ dispatch.Due) (ownChange[*backendNode], error) {
	r := backendReading{}
	b, err := a.Backend()
	if err == nil {
		r.state, r.settings = llm.StateOf(b), b.Info().Settings
		r.chosen, err = a.backendChosen()
	}
	r.err = err
	r.statusLineMissing, err = a.statusLineMissing()
	return func(n *backendNode) (bool, error) { return holds(&n.reading, r), nil }, err
}

type BackendState struct {
	llm.State
	Chosen bool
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
	case b == nil:
	case b.err != nil:
		out = append(out, setupProblem(said.TextOf(b.err), said.Text{}, problem.Error))
	case !b.state.Problem.IsZero():
		fix := b.choose()
		if b.state.SignIn != "" {
			fix = said.T("sign in: `", said.Cmd("auth", "login", b.state.SignIn), "`; or ", fix)
		}
		out = append(out, setupProblem(b.state.Status(), fix, problem.Error))
	case !b.chosen:
		out = append(out, setupProblem(said.T("no model backend is chosen yet: prompts run with the default, "+b.state.Name), b.choose(), problem.Attention))
	}
	var u *usage.Report
	if read := n.usage.Load(); read != nil {
		u = &read.Value
	}
	if u != nil && u.CantRead && b != nil && b.statusLineMissing {
		out = append(out, setupProblem(said.T("the plan's usage can't be read: "+u.ReadError), said.T("read it from the Claude Code status line instead: `", said.Cmd("usage", "statusline", "install"), "`"), problem.Error))
	}
	if u != nil && u.Over {
		out = append(out, problem.Problem{What: said.T("scheduled runs don't start: " + u.Reason), Fix: said.T(u.Fix), Severity: problem.Attention})
	}
	return statustree.Verdict{Problems: append(out, n.unspent.problems("what runs cost can't be saved, so the budget forgets it when the daemon stops")...)}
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

func (n *backendNode) Implies() []statustree.Node {
	var out []statustree.Node
	for _, x := range n.a.signInsOfBackends() {
		out = append(out, &SignIn{name: x.Name})
	}
	return out
}

func (n *backendNode) joined(g *graph) {
	n.a = g.app
	spent, err := archive.Open(g.app.Layout.Spent(), weekOfSpend)
	if err != nil {
		logf("the week's spend can't all be read: %v", err)
	}
	n.spent.Store(spent)
}

func (n *backendNode) spends() *archive.Archive[spend] {
	if spent := n.spent.Load(); spent != nil {
		return spent
	}
	return archive.InMemory(weekOfSpend)
}

func (n *backendNode) spend(s spend) effect {
	if _, err := n.spends().Append(s); n.unspent.saved("what a run cost", err) {
		return changed(n)
	}
	return changed()
}

func (n *backendNode) spending() []spend { return n.spends().Kept() }

func (n *backendNode) Key() string { return n.Name() }
