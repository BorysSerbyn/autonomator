package engine

import (
	"maps"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type object interface {
	statustree.Node
	define(g *graph)
}

type fromAFile interface {
	statustree.Node
	present() bool
	needs() Dependencies
}

type saver interface {
	saved() any
	restore(s atomicfile.States, key string) error
}

type leavesByItself interface{ leavesByItself() }

type edge struct {
	to  Dependency
	off bool
}

type links struct{ below atomic.Pointer[[]edge] }

func (e *links) Below() []statustree.Node { return below(e.edges()) }

func below(es []edge) []statustree.Node {
	var out []statustree.Node
	for _, b := range es {
		out = append(out, b.to)
	}
	return out
}

func (e *links) edges() []edge {
	if b := e.below.Load(); b != nil {
		return *b
	}
	return nil
}

type linked interface {
	statustree.Node
	edges() []edge
}

func (e *links) link(below []edge) { e.below.Store(&below) }

func (g *graph) forgetUnreached(reached map[string]bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var gone []string
	maps.DeleteFunc(g.kept, func(key string, n statustree.Node) bool {
		_, saves := n.(saver)
		_, leaves := n.(leavesByItself)
		drops := !saves && !leaves && !reached[key] && !g.installed[key]
		if drops {
			gone = append(gone, key)
		}
		return drops
	})
	g.dropped(gone)
}

func (g *graph) drop(key string) {
	delete(g.kept, key)
	delete(g.saved, key)
	delete(g.things, key)
	g.dropped([]string{key})
}

type bringsComponents interface {
	statustree.Node
	bring(g *graph)
	components() []hookOwner
}

type joinsGraph interface {
	joined(g *graph)
}

type hearsDrops interface {
	dropped(keys []string)
}

func (g *graph) dropped(keys []string) {
	if len(keys) == 0 {
		return
	}
	for _, n := range g.kept {
		if h, ok := n.(hearsDrops); ok {
			h.dropped(keys)
		}
	}
}

func keep[T statustree.Node](g *graph, n T) T {
	key := n.Key()
	if kept, ok := known(g, n); ok {
		return kept
	}
	if j, joins := statustree.Node(n).(joinsGraph); joins {
		j.joined(g)
	}
	if b, brings := statustree.Node(n).(bringsComponents); brings {
		b.bring(g)
	}
	g.mu.Lock()
	kept, ok := g.kept[key].(T)
	if !ok {
		kept = n
		g.kept[key] = n
		if sv, saves := statustree.Node(n).(saver); saves {
			entries, path, called := g.savedFor(n)
			if err := sv.restore(entries, key); err != nil {
				g.unreadable[path] = append(g.unreadable[path], called+" couldn't be read: "+err.Error())
			}
		}
	}
	g.mu.Unlock()
	if !ok {
		if o, defines := statustree.Node(n).(object); defines {
			o.define(g)
		}
	}
	return kept
}

func (g *graph) savedFor(n statustree.Node) (entries atomicfile.States, path, entry string) {
	l := g.app.Layout
	if _, thing := n.(statustree.UserDefined); thing {
		path = l.StateOf(n.Key())
		return g.things, path, l.called(path)
	}
	return g.saved, l.State(), "state.json's entry for " + n.Key()
}

func known[T statustree.Node](g *graph, n T) (T, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if kept, ok := g.kept[n.Key()].(T); ok {
		return kept, true
	}
	return n, false
}

func (g *graph) has(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.kept[key] != nil
}

func (g *graph) hold(n statustree.Node) statustree.Node {
	n = keep(g, n)
	g.mu.Lock()
	defer g.mu.Unlock()
	key := n.Key()
	g.installed[key] = true
	if g.installing != nil {
		g.installing[key] = true
	}
	return n
}

func (g *graph) defineAll() {
	all := allKept[object](g)
	for _, linksOut := range []bool{true, false} {
		for _, o := range all {
			if _, ok := o.(linked); ok == linksOut {
				o.define(g)
			}
		}
	}
}

func allKept[T statustree.Node](g *graph) []T {
	return nodesWhere[T](g, func(string) bool { return true })
}

func installed[T statustree.Node](g *graph) []T {
	return nodesWhere[T](g, func(key string) bool { return g.installed[key] })
}

func nodesWhere[T statustree.Node](g *graph, with func(key string) bool) []T {
	g.mu.Lock()
	defer g.mu.Unlock()
	var keys []string
	for key, n := range g.kept {
		if _, ok := n.(T); ok && with(key) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	out := make([]T, len(keys))
	for i, key := range keys {
		out[i] = g.kept[key].(T)
	}
	return out
}

func (g *graph) lookup(ds Dependencies) []edge {
	var out []edge
	for _, d := range ds {
		if kept, ok := known(g, d.to); ok {
			out = append(out, edge{kept, d.off})
		}
	}
	return out
}

func (g *graph) nodes(ds Dependencies) []edge {
	out := make([]edge, len(ds))
	for i, d := range ds {
		out[i] = edge{keep(g, d.to), d.off}
	}
	return out
}

func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}

type underTheHead interface {
	statustree.Node
	belowTheApp()
}

type kindless struct{}

func (kindless) Below() []statustree.Node { return nil }
func (kindless) Notifies() bool           { return false }
func (kindless) belowTheApp()             {}
