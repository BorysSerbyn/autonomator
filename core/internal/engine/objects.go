package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type savedThing interface {
	statustree.UserDefined
	saved() any
	restore(states atomicfile.States, key string) error
}

type needing interface {
	statustree.Node
	needs() Dependencies
}

type edge struct {
	to  Dependency
	off bool
}

func below(es []edge) []statustree.Node {
	var out []statustree.Node
	for _, b := range es {
		out = append(out, b.to)
	}
	return out
}

type linked interface {
	statustree.Node
	edges() []edge
}

func (g *graph) join(n statustree.Node) {
	if o, mine := n.(savedThing); mine {
		g.restored(o)
	}
	if t, tended := n.(thing); tended {
		t.joined(g)
		t.tend(g)
	}
}

func (g *graph) restored(o savedThing) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := o.Key()
	if err := o.restore(g.things, key); err != nil {
		path := g.app.Layout.StateOf(key)
		g.unreadable[path] = append(g.unreadable[path], g.app.Layout.called(path)+" couldn't be read: "+err.Error())
	}
}

func made[T statustree.Node](g *graph, n T) (T, bool) {
	is, ok := g.exists.At(n.Key()).(T)
	return is, ok && reflect.TypeOf(is) == reflect.TypeOf(n)
}

func known[T statustree.Node](g *graph, n T) T {
	is, _ := made(g, n)
	return is
}

func (g *graph) has(key string) bool { return g.exists.At(key) != nil }

func all[T statustree.Node](g *graph) []T {
	var out []T
	for _, n := range g.exists.All() {
		if n, ok := n.(T); ok {
			out = append(out, n)
		}
	}
	return out
}

func installed[T statustree.Node](g *graph) []T {
	return slices.DeleteFunc(all[T](g), func(n T) bool {
		p, may := statustree.Node(n).(interface{ present() bool })
		return may && !p.present()
	})
}

func (g *graph) lookup(ds Dependencies) []edge {
	var out []edge
	for _, d := range ds {
		if is, ok := made(g, d.to); ok {
			out = append(out, edge{is, d.off})
		}
	}
	return out
}

func (ds Dependencies) nodes() []statustree.Node { return below(ds) }

func (g *graph) unready(n statustree.Node) error {
	of, _ := n.(needing)
	if of == nil {
		return nil
	}
	return g.unread(of.needs())
}

func (g *graph) unread(needed Dependencies) error {
	seen := map[string]bool{}
	var in func(needed Dependencies) error
	in = func(needed Dependencies) error {
		for _, d := range needed {
			if seen[d.to.Key()] {
				continue
			}
			seen[d.to.Key()] = true
			n, ok := made(g, d.to)
			if !ok || !statustree.Ready(n) {
				return fmt.Errorf("the %s %s isn't read yet", d.to.called(), d.to.Name())
			}
			if of, needs := n.(needing); needs {
				if err := in(of.needs()); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return in(needed)
}

func (g *graph) checkWhatStops(ctx context.Context, needed Dependencies) {
	var checks, takers []*Hook
	for _, n := range needsOf(g.lookup(needed)) {
		of, tended := n.to.(interface {
			check() *Hook
			takers() []*Hook
		})
		stops := blocking(n.to) != nil
		if !tended || !stops && statustree.Ready(n.to) {
			continue
		}
		if h := of.check(); h != nil {
			checks = append(checks, h)
		}
		if stops {
			takers = append(takers, of.takers()...)
		}
	}
	if len(checks) > 0 {
		_ = errors.Join(g.run(ctx, checks...), g.run(ctx, takers...))
	}
}

func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}

type rightBelowTheApp interface {
	statustree.Node
	belowTheApp()
}

type leafOfTheApp struct{}

func (leafOfTheApp) Below() []statustree.Node { return nil }
func (leafOfTheApp) belowTheApp()             {}
