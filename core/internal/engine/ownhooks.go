package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type thing interface {
	statustree.Node
	statustree.Tended
	joined(g *graph)
	tend(g *graph)
	tendedBy() *tending
	check() Hook
}

type appHook interface {
	Hook
	failure() *problem.Problem
}

type loopElement interface {
	appHook
	drawn() runstatus.Element
}

type tending struct {
	g        *graph
	hooks    []appHook
	elements []loopElement
	sensors  []Hook
	checker  Hook
	taker    Hook
	streams  []*heldStream
}

func (t *tending) joined(g *graph) { t.g = g }

func (t *tending) tendedBy() *tending { return t }

func (t *tending) check() Hook { return t.checker }

func (t *tending) add(h appHook) { t.hooks = append(t.hooks, h) }

func (t *tending) addElement(e loopElement) {
	t.add(e)
	t.elements = append(t.elements, e)
}

func (t *tending) Elements() []runstatus.Element {
	es := make([]runstatus.Element, 0, len(t.elements))
	for _, e := range t.elements {
		if inForce(e.Triggers()) {
			es = append(es, e.drawn())
		}
	}
	return es
}

func (t *tending) TendingProblems() []problem.Problem {
	var out []problem.Problem
	for _, h := range t.hooks {
		if p := h.failure(); p != nil && inForce(h.Triggers()) {
			out = append(out, *p)
		}
	}
	for _, s := range t.streams {
		if p := s.failure(); p != nil {
			out = append(out, *p)
		}
	}
	return out
}
