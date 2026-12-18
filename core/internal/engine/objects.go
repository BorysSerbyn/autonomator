package engine

import (
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type object interface {
	Node
	define(g *graph)
}

type saver interface {
	saved() any
	restore(s atomicfile.States, key string) error
}

type held interface{ held() bool }

type ownedHook struct {
	hook    *Hook
	gathers bool
}

func (n ownedHook) Name() string           { return n.hook.Name }
func (ownedHook) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (ownedHook) Below() []Node            { return nil }
func (n ownedHook) ownHook() *Hook         { return n.hook }
func (n ownedHook) unread() bool           { return n.gathers && n.hook.LastRun() == nil }

func (n ownedHook) Key() string {
	if n.gathers {
		return "gatherer:" + n.hook.Name
	}
	return "chore:" + n.hook.Name
}

func (n ownedHook) Problems() []problem.Problem {
	if run := n.hook.LastRun(); run != nil && run.Outcome == runstatus.OutcomeFailed {
		return []problem.Problem{{What: said.T("can't " + n.hook.Name + ": " + run.Reason), Severity: problem.Attention}}
	}
	return nil
}

type hooked interface {
	Node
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

func (e *links) Below() []Node {
	var out []Node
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
	Node
	link(below []edge)
	edges() []edge
}

func (e *links) link(below []edge) { e.below.Store(&below) }

func (g *graph) forgetUnreached(reached map[string]bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.DeleteFunc(g.kept, func(key string, n Node) bool {
		_, saves := n.(saver)
		return !saves && !reached[key] && !g.installed[key]
	})
}

func (g *graph) forget(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for key, n := range g.kept {
		if _, ok := n.(owner); ok && n.Name() == name {
			g.drop(key)
		}
	}
}

func (g *graph) drop(key string) {
	delete(g.kept, key)
	delete(g.saved, key)
}

func keep[T Node](g *graph, n T) T {
	g.mu.Lock()
	kept, ok := g.kept[n.Key()].(T)
	if !ok {
		kept = n
		g.kept[n.Key()] = n
		if sv, saves := Node(n).(saver); saves {
			if err := sv.restore(g.saved, n.Key()); err != nil {
				logf("state: %s: %v", n.Key(), err)
			}
		}
	}
	g.mu.Unlock()
	if !ok {
		if o, defines := Node(n).(object); defines {
			o.define(g)
		}
		g.regather.Store(true)
	}
	return kept
}

func known[T Node](g *graph, n T) (T, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if kept, ok := g.kept[n.Key()].(T); ok {
		return kept, true
	}
	return n, false
}

func (g *graph) hold(n Node) Node {
	n = keep(g, n)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.installed[n.Key()] = true
	if g.installing != nil {
		g.installing[n.Key()] = true
	}
	return n
}

func (g *graph) defineAll() {
	for _, o := range allKept[object](g) {
		o.define(g)
	}
}

func allKept[T Node](g *graph) []T {
	return nodesWhere[T](g, func(string) bool { return true })
}

func installed[T Node](g *graph) []T {
	return nodesWhere[T](g, func(key string) bool { return g.installed[key] })
}

func nodesWhere[T Node](g *graph, with func(key string) bool) []T {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []T
	for key, n := range g.kept {
		if t, ok := n.(T); ok && with(key) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b T) int { return strings.Compare(a.Key(), b.Key()) })
	return out
}

func (g *graph) nodes(ds Dependencies) []edge {
	out := make([]edge, len(ds))
	for i, d := range ds {
		out[i] = edge{keep(g, d.to), d.off}
	}
	return out
}

type owner interface {
	Node
	own() *installationState
}

type installationState struct {
	trusted  atomic.Pointer[trust.Record]
	approved atomic.Pointer[approved]
	compared atomic.Pointer[comparison]

	pausedPastRate atomic.Pointer[said.Text]
}

type approved struct {
	ap  trust.Approval
	err error
	fix said.Text
}

type comparison struct {
	ap      *approved
	rec     *trust.Record
	changes []string
	trusted bool
}

type savedInstallation struct {
	Trust          *trust.Record `json:"trust,omitempty"`
	PausedPastRate *said.Text    `json:"pausedPastRate,omitempty"`
}

func (s *installationState) own() *installationState { return s }

func (s *installationState) saved() any {
	v := savedInstallation{Trust: s.trusted.Load(), PausedPastRate: s.pausedPastRate.Load()}
	if v.Trust == nil && v.PausedPastRate == nil {
		return nil
	}
	return v
}

func (s *installationState) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedInstallation](states, key)
	s.trusted.Store(v.Trust)
	s.pausedPastRate.Store(v.PausedPastRate)
	return err
}

func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}
