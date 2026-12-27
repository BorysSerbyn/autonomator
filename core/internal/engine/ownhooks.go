package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type thing interface {
	statustree.Node
	statustree.Tended
	joined(g *graph)
	tend(g *graph)
	tendedBy() *tending
	check() Hook
	itsHooks() []Hook
}

type appHook interface {
	Hook
	failure() *problem.Problem
	drawn() runstatus.Element
}

type tending struct {
	g        *graph
	hooks    []appHook
	sensors  []Hook
	checker  Hook
	taker    Hook
	streams  []*heldStream
	starters []Hook
	hanging  shownValue[[]string]
	lines    value[[]line]
}

type line struct {
	to  statustree.Node
	off bool
}

func (t *tending) joined(g *graph) { t.g = g }

func (t *tending) tendedBy() *tending { return t }

func (t *tending) goTo(is []line) {
	if !slices.Equal(t.goesTo(), is) {
		t.lines.Store(&is)
	}
}

func (t *tending) goesTo() []line {
	if is := t.lines.Load(); is != nil {
		return *is
	}
	return nil
}

func (t *tending) Below() (below []statustree.Node) {
	for _, l := range t.goesTo() {
		below = append(below, l.to)
	}
	return below
}

func (t *tending) hangs(hook string) bool {
	is := t.hanging.Load()
	return is != nil && slices.Contains(*is, hook)
}

func (t *tending) check() Hook { return t.checker }

func (t *tending) itsHooks() []Hook {
	var all []Hook
	for _, h := range t.hooks {
		all = append(all, h)
	}
	return all
}

func (t *tending) Elements() []runstatus.Element {
	es := []runstatus.Element{}
	for _, h := range t.hooks {
		if e := h.drawn(); e.Kind != "" && h.inForce() {
			es = append(es, e)
		}
	}
	return es
}

func (t *tending) TendingProblems() []problem.Problem {
	var out []problem.Problem
	for _, h := range t.hooks {
		if p := h.failure(); p != nil && h.inForce() {
			out = append(out, *p)
		}
	}
	for _, s := range t.streams {
		if p := s.failure(); p != nil {
			out = append(out, *p)
		}
	}
	return append(out, t.stuck()...)
}

func (t *tending) stuck() []problem.Problem {
	var out []problem.Problem
	if since := t.hanging.Load(); since != nil {
		for _, began := range *since {
			out = append(out, problem.Problem{What: said.T("it's stuck, and may be out of date: it began to " + began + " more than a minute ago and hasn't finished"), Fix: restartTheDaemon(), Severity: problem.Error, PassesPause: true})
		}
	}
	return out
}

func restartTheDaemon() said.Text {
	return said.T("restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`")
}
