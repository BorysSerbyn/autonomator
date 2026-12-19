package engine

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type object interface {
	statustree.Node
	define(g *graph)
}

func notLoaded() *problem.Problem {
	return &problem.Problem{What: said.T("isn't loaded yet"), Severity: problem.Error}
}

type saver interface {
	saved() any
	restore(s atomicfile.States, key string) error
}

type ownedHook struct {
	hook     *Hook
	gathers  bool
	severity problem.Severity
}

func (n ownedHook) Name() string           { return n.hook.Name }
func (ownedHook) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (ownedHook) Below() []statustree.Node { return nil }
func (n ownedHook) ownHook() *Hook         { return n.hook }
func (n ownedHook) unread() bool           { return n.gathers && n.hook.LastRun() == nil }
func (ownedHook) Notifies() bool           { return false }

func (n ownedHook) Kind() runstatus.Kind {
	if n.gathers {
		return runstatus.KindGatherer
	}
	return runstatus.KindChore
}

func (n ownedHook) Problems() []problem.Problem {
	if run := n.hook.LastRun(); run != nil && run.Outcome == runstatus.OutcomeFailed {
		return []problem.Problem{{What: said.T("can't " + n.hook.Name + ": " + run.Reason), Severity: cmp.Or(n.severity, problem.Attention)}}
	}
	return nil
}

type hooked interface {
	statustree.Node
	ownHook() *Hook
}

type hookOwner interface {
	hooked
	unread() bool
}

type edge struct {
	to  Dependency
	off bool
}

type links struct{ below atomic.Pointer[[]edge] }

func (e *links) Below() []statustree.Node {
	var out []statustree.Node
	for _, b := range e.edges() {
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
	link(below []edge)
	edges() []edge
}

func (e *links) link(below []edge) { e.below.Store(&below) }

func (g *graph) forgetUnreached(reached map[string]bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.DeleteFunc(g.kept, func(key string, n statustree.Node) bool {
		_, saves := n.(saver)
		return !saves && !reached[key] && !g.installed[key]
	})
}

func (g *graph) drop(key string) {
	delete(g.kept, key)
	delete(g.saved, key)
}

func keep[T statustree.Node](g *graph, n T) T {
	key := statustree.Key(n)
	g.mu.Lock()
	kept, ok := g.kept[key].(T)
	if !ok {
		kept = n
		g.kept[key] = n
		if sv, saves := statustree.Node(n).(saver); saves {
			if err := sv.restore(g.saved, key); err != nil {
				g.unreadable = append(g.unreadable, "entry for "+key+" couldn't be read: "+err.Error())
			}
		}
	}
	g.mu.Unlock()
	if !ok {
		if o, defines := statustree.Node(n).(object); defines {
			o.define(g)
		}
		g.regather.Store(true)
	}
	return kept
}

func known[T statustree.Node](g *graph, n T) (T, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if kept, ok := g.kept[statustree.Key(n)].(T); ok {
		return kept, true
	}
	return n, false
}

func (g *graph) hold(n statustree.Node) statustree.Node {
	n = keep(g, n)
	g.mu.Lock()
	defer g.mu.Unlock()
	key := statustree.Key(n)
	g.installed[key] = true
	if g.installing != nil {
		g.installing[key] = true
	}
	return n
}

func (g *graph) defineAll() {
	for _, o := range allKept[object](g) {
		o.define(g)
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
	var out []T
	for key, n := range g.kept {
		if t, ok := n.(T); ok && with(key) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b T) int { return strings.Compare(statustree.Key(a), statustree.Key(b)) })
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
