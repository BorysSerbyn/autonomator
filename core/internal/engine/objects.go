package engine

import (
	"context"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Node interface {
	problem.Thing
	Problems() []problem.Problem
	Below() []Node
}

type object interface {
	Node
	definition() Dependency
	gather(ctx context.Context, a *App) error
}

type held interface{ held() bool }

type edges struct{ below atomic.Pointer[[]Node] }

func (e *edges) Below() []Node {
	if b := e.below.Load(); b != nil {
		return *b
	}
	return nil
}

type linked interface{ link(below []Node) }

func (e *edges) link(below []Node) { e.below.Store(&below) }

type graph struct {
	a         *App
	mu        sync.Mutex
	kept      map[string]Node
	used      map[string]bool
	gatherers []*gatherer
	scheduler atomic.Pointer[said.Text]
	remotes   func() []runstatus.Remote
}

func newGraph() *graph { return &graph{kept: map[string]Node{}, used: map[string]bool{}} }

func (a *App) graph() *graph { return newGraph().reload(a) }

func (g *graph) reload(a *App) *graph {
	g.mu.Lock()
	g.a, g.used = a, map[string]bool{}
	g.mu.Unlock()
	return g
}

func (g *graph) remoteStates() []runstatus.Remote {
	if g.remotes == nil {
		return nil
	}
	return g.remotes()
}

func (g *graph) schedulerProblem() said.Text {
	if p := g.scheduler.Load(); p != nil {
		return *p
	}
	return said.Text{}
}

func (g *graph) forgetUnused() {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.DeleteFunc(g.kept, func(key string, _ Node) bool { return !g.used[key] })
}

func (g *graph) keep(key string, made func() Node) (n Node, kept, fresh bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	n, kept = g.kept[key]
	if !kept {
		n = made()
		g.kept[key] = n
	}
	fresh = !g.used[key]
	g.used[key] = true
	return n, kept, fresh
}

func (g *graph) object(d Dependency) object {
	n, kept, fresh := g.keep(d.called()+":"+d.Name(), func() Node { return d.object() })
	o := n.(object)
	if fresh {
		g.fill(o, kept)
	}
	return o
}

func (g *graph) gatherersOf(kind string) []*gatherer {
	var out []*gatherer
	for _, gt := range g.gatherers {
		if gt.kind == kind {
			out = append(out, gt)
		}
	}
	return out
}

func (g *graph) added(n Node, kind string, kept bool) {
	if kept {
		return
	}
	for _, gt := range g.gatherersOf(kind) {
		gt.added(context.Background(), g.a, n)
	}
}

func (g *graph) gathering(gatherers ...*gatherer) *graph {
	for _, gt := range gatherers {
		gt.g = g
	}
	g.gatherers = gatherers
	return g
}

func (g *graph) of(kind string) []Node {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []Node
	for key, n := range g.kept {
		if o, ok := n.(object); ok && o.definition().called() == kind || key == kind {
			out = append(out, n)
		}
	}
	return out
}

func (g *graph) fill(o object, kept bool) {
	kind := o.definition().called()
	if !slices.ContainsFunc(g.gatherersOf(kind), func(gt *gatherer) bool { return gt.owns }) {
		_ = o.gather(context.Background(), g.a)
	}
	g.added(o, kind, kept)
	if sub, ok := o.definition().(Dependent); ok {
		o.(linked).link(g.nodes(sub.Dependencies(g.a)))
	}
}

func (g *graph) nodes(ds Dependencies) []Node {
	out := make([]Node, len(ds))
	for i, d := range ds {
		out[i] = g.object(d.Dependency)
	}
	return out
}

func problemsBelow(top Node) []problem.Problem {
	var out []problem.Problem
	seen := map[Node]bool{}
	var visit func(n Node)
	visit = func(n Node) {
		if seen[n] {
			return
		}
		seen[n] = true
		on := problem.Thing(n)
		if o, ok := n.(object); ok {
			on = o.definition()
		}
		ps := n.Problems()
		for _, p := range ps {
			p.On = on
			out = append(out, p)
		}
		if problem.Blocking(ps) != nil {
			return
		}
		for _, b := range n.Below() {
			visit(b)
		}
	}
	visit(top)
	return out
}
