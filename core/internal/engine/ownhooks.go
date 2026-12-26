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
	owned() *ownHooks
	check() Hook
}

type ownHook interface {
	Hook
	LastRun() *runstatus.Run
	failure() *problem.Problem
	inALoop() *runstatus.Element
}

type ownHooks struct {
	g       *graph
	hooks   []ownHook
	sensors []Hook
	checker Hook
	taker   Hook
	streams []*heldStream
}

func (o *ownHooks) joined(g *graph) { o.g = g }

func (o *ownHooks) owned() *ownHooks { return o }

func (o *ownHooks) check() Hook { return o.checker }

func (o *ownHooks) owns(h ownHook) { o.hooks = append(o.hooks, h) }

func (o *ownHooks) Elements() []runstatus.Element {
	es := make([]runstatus.Element, 0, len(o.hooks))
	for _, h := range o.hooks {
		if e := h.inALoop(); e != nil {
			es = append(es, *e)
		}
	}
	return es
}

func (o *ownHooks) TendingProblems() []problem.Problem {
	var out []problem.Problem
	for _, h := range o.hooks {
		if p := h.failure(); p != nil {
			out = append(out, *p)
		}
	}
	for _, s := range o.streams {
		if p := s.failure(); p != nil {
			out = append(out, *p)
		}
	}
	return out
}
