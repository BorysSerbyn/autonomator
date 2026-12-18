package engine

import (
	"context"
	"encoding/json"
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
	definition() Dependency
	gather(ctx context.Context, a *App) error
}

type saver interface {
	saved() any
	restore(s atomicfile.States, key string) error
}

type held interface{ held() bool }

type ownedHook struct{ hook *Hook }

func (n ownedHook) Name() string           { return n.hook.Name }
func (ownedHook) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (ownedHook) Below() []Node            { return nil }
func (n ownedHook) ownHook() *Hook         { return n.hook }
func (ownedHook) unread() bool             { return false }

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

type edges struct{ below atomic.Pointer[[]Node] }

func (e *edges) Below() []Node {
	if b := e.below.Load(); b != nil {
		return *b
	}
	return nil
}

type linked interface{ link(below []Node) }

func (e *edges) link(below []Node) { e.below.Store(&below) }

func (g *graph) daemonProblem() said.Text {
	if p := g.failing.Load(); p != nil {
		return *p
	}
	return said.Text{}
}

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
			delete(g.kept, key)
			delete(g.saved, key)
		}
	}
}

func (g *graph) made(key string, made func() Node) Node {
	n := made()
	g.kept[key] = n
	if sv, ok := n.(saver); ok {
		if err := sv.restore(g.saved, key); err != nil {
			logf("state: %s: %v", key, err)
		}
	}
	return n
}

func (g *graph) keep(key string, made func() Node) (n Node, kept bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	n, kept = g.kept[key]
	if !kept {
		n = g.made(key, made)
	}
	return n, kept
}

func (g *graph) object(d Dependency) object {
	n, kept := g.keep(objectKey(d), func() Node { return d.object() })
	o := n.(object)
	if !kept {
		g.fill(o, false)
	}
	return o
}

func (g *graph) refill() {
	g.mu.Lock()
	var all []object
	for _, n := range g.kept {
		if o, ok := n.(object); ok {
			all = append(all, o)
		}
	}
	g.mu.Unlock()
	for _, o := range all {
		g.fill(o, true)
	}
}

func installed[T Node](g *graph) []T {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []T
	for key, n := range g.kept {
		if t, ok := n.(T); ok && g.installed[key] {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b T) int { return strings.Compare(a.Key(), b.Key()) })
	return out
}

func (g *graph) of(kind string) []Node {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []Node
	for key, n := range g.kept {
		if o, ok := n.(object); ok && o.definition().called() == kind || !ok && key == kind {
			out = append(out, n)
		}
	}
	return out
}

func (g *graph) fill(o object, kept bool) {
	_ = o.gather(context.Background(), g.current())
	if !kept {
		g.regather.Store(true)
	}
	if sub, ok := o.definition().(Dependent); ok {
		o.(linked).link(g.nodes(sub.Dependencies(g.current())))
	}
}

func (g *graph) nodes(ds Dependencies) []Node {
	out := make([]Node, len(ds))
	for i, d := range ds {
		out[i] = g.object(d.Dependency)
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

func (g *graph) hold(key string, made func() Node) Node {
	g.mu.Lock()
	defer g.mu.Unlock()
	n, ok := g.kept[key]
	if !ok {
		n = g.made(key, made)
	}
	g.installed[key] = true
	if g.installing != nil {
		g.installing[key] = true
	}
	return n
}

func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}

func cloned[T any](v T) T {
	var out T
	if raw, err := json.Marshal(v); err != nil || json.Unmarshal(raw, &out) != nil {
		return v
	}
	return out
}
