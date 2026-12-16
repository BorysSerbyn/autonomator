package engine

import (
	"maps"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

type Node interface {
	problem.Thing
	Problems() []problem.Problem
	Below() []Node
}

type object interface {
	Node
	definition() Dependency
	gather(a *App)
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
	a           *App
	mu          sync.Mutex
	objs        map[string]object
	automations map[string]*automation
	used        map[string]bool
}

func newGraph() *graph {
	return &graph{objs: map[string]object{}, automations: map[string]*automation{}, used: map[string]bool{}}
}

func (a *App) graph() *graph { return newGraph().reload(a) }

func (g *graph) reload(a *App) *graph {
	g.mu.Lock()
	g.a, g.used = a, map[string]bool{}
	g.mu.Unlock()
	return g
}

func (g *graph) forgetUnused() {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.DeleteFunc(g.objs, func(key string, _ object) bool { return !g.used[key] })
	maps.DeleteFunc(g.automations, func(name string, _ *automation) bool { return !g.used["automation:"+name] })
}

func (g *graph) object(d Dependency) object {
	key := d.called() + ":" + d.Name()
	g.mu.Lock()
	o, kept := g.objs[key]
	if !kept {
		o = d.object()
		g.objs[key] = o
	}
	fresh := !g.used[key]
	g.used[key] = true
	g.mu.Unlock()
	if fresh {
		g.fill(o)
	}
	return o
}

func (g *graph) automation(x *Hook) *automation {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.automations[x.Name()]
	if n == nil {
		n = &automation{}
		g.automations[x.Name()] = n
	}
	n.x, g.used["automation:"+x.Name()] = x, true
	return n
}

func (g *graph) fill(o object) {
	o.gather(g.a)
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
