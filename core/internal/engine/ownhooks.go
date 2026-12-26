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
	drawn() (is runstatus.Element, anElement bool)
}

type tending struct {
	g       *graph
	hooks   []appHook
	sensors []Hook
	checker Hook
	taker   Hook
	streams []*heldStream
}

func (t *tending) joined(g *graph) { t.g = g }

func (t *tending) tendedBy() *tending { return t }

func (t *tending) check() Hook { return t.checker }

func (t *tending) Elements() []runstatus.Element {
	es := []runstatus.Element{}
	for _, h := range t.hooks {
		if e, anElement := h.drawn(); anElement && inForce(h.Triggers()) {
			es = append(es, e)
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
