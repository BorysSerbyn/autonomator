package engine

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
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

type readsWhatsItsOwn interface {
	statustree.Node
	hasRead() bool
}

func holdsNothingAnymore(n statustree.Node) bool {
	is, ok := n.(interface {
		existing.Implying
		readsWhatsItsOwn
		present() bool
	})
	return ok && is.hasRead() && !is.present() && !existing.AnswersWithItself(is)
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

type joinsGraph interface {
	joined(g *graph)
}

func (g *graph) join(n statustree.Node) {
	if o, mine := n.(savedThing); mine {
		g.restored(o)
	}
	if j, joins := n.(joinsGraph); joins {
		j.joined(g)
	}
	if t, tended := n.(thing); tended {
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
	if is, ok := made(g, n); ok {
		return is
	}
	return n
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

func (g *graph) unready(ds Dependencies) error {
	seen := map[string]bool{}
	var in func(ds Dependencies) error
	in = func(ds Dependencies) error {
		for _, d := range ds {
			if seen[d.to.Key()] {
				continue
			}
			seen[d.to.Key()] = true
			n, ok := made(g, d.to)
			if r, reads := n.(readsWhatsItsOwn); !ok || reads && !r.hasRead() {
				return fmt.Errorf("the %s %s isn't read yet", d.to.called(), d.to.Name())
			}
			if n, ok := n.(needing); ok {
				if err := in(n.needs()); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return in(ds)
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
