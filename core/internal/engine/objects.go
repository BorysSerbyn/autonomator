package engine

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"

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
	on         atomic.Pointer[App]
	loading    sync.Mutex
	mu         sync.Mutex
	kept       map[string]Node
	used       map[string]bool
	installed  map[string]bool
	installing map[string]bool
	gatherers  []*gatherer
	scheduler  atomic.Pointer[said.Text]
	remotes    func() []runstatus.Remote
}

func newGraph() *graph {
	return &graph{kept: map[string]Node{}, used: map[string]bool{}, installed: map[string]bool{}}
}

func (a *App) graph() *graph { return newGraph().reload(a) }

func (g *graph) current() *App { return g.on.Load() }

func (g *graph) reload(a *App) *graph {
	g.mu.Lock()
	g.used = map[string]bool{}
	g.on.Store(a)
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
	maps.DeleteFunc(g.kept, func(key string, _ Node) bool { return !g.used[key] && !g.installed[key] })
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
		gt.added(context.Background(), g.current(), n)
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
		if o, ok := n.(object); ok && o.definition().called() == kind || !ok && key == kind {
			out = append(out, n)
		}
	}
	return out
}

func (g *graph) fill(o object, kept bool) {
	kind := o.definition().called()
	if !slices.ContainsFunc(g.gatherersOf(kind), func(gt *gatherer) bool { return gt.owns }) {
		_ = o.gather(context.Background(), g.current())
	}
	g.added(o, kind, kept)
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

type owner interface {
	Node
	own() *installationState
}

type installationState struct {
	trusted atomic.Pointer[trust.Record]
	ran     atomic.Pointer[runstatus.Ran]
}

type savedInstallation struct {
	Trust *trust.Record  `json:"trust,omitempty"`
	Runs  *runstatus.Ran `json:"runs,omitempty"`
}

func (s *installationState) own() *installationState { return s }

func (s *installationState) runs() runstatus.Ran {
	if r := s.ran.Load(); r != nil {
		return cloned(*r)
	}
	return runstatus.Ran{}
}

func (s *installationState) changeRuns(change func(*runstatus.Ran)) {
	r := s.runs()
	change(&r)
	s.ran.Store(&r)
}

func (s *installationState) saved() any {
	v := savedInstallation{Trust: s.trusted.Load(), Runs: s.ran.Load()}
	if v.Trust == nil && v.Runs == nil {
		return nil
	}
	return v
}

func (s *installationState) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedInstallation](states, key)
	s.trusted.Store(v.Trust)
	s.ran.Store(v.Runs)
	return err
}

func (g *graph) hold(key string, made func() Node) Node {
	g.mu.Lock()
	defer g.mu.Unlock()
	n, ok := g.kept[key]
	if !ok {
		n = made()
		g.kept[key] = n
	}
	g.installed[key] = true
	if g.installing != nil {
		g.installing[key] = true
	}
	return n
}

const appKey = "core"

type coreNotes struct {
	notes atomic.Pointer[map[string]notifications.File]
}

func (n *coreNotes) notesOwn() *coreNotes { return n }

func (g *graph) notes() *coreNotes {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.kept[appKey].(interface{ notesOwn() *coreNotes }).notesOwn()
}

type savedApp struct {
	Notifications map[string]notifications.File `json:"notifications,omitempty"`
}

func (n *coreNotes) saved() any {
	notes := n.notes.Load()
	if notes == nil || len(*notes) == 0 {
		return nil
	}
	return savedApp{Notifications: *notes}
}

func (n *coreNotes) restore(s atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedApp](s, key)
	n.notes.Store(&v.Notifications)
	return err
}

func (n *coreNotes) notesOf(remote string) *notifications.File {
	f := notifications.File{}
	if notes := n.notes.Load(); notes != nil {
		f = (*notes)[remote]
	}
	return &notifications.File{Notifications: slices.Clone(f.Notifications)}
}

func (n *coreNotes) changeNotes(remote string, change func(f *notifications.File) error) error {
	f := n.notesOf(remote)
	if err := change(f); err != nil {
		return err
	}
	n.setNotes(func(m map[string]notifications.File) { m[remote] = *f })
	return nil
}

func (n *coreNotes) setNotes(change func(m map[string]notifications.File)) {
	m := map[string]notifications.File{}
	if notes := n.notes.Load(); notes != nil {
		maps.Copy(m, *notes)
	}
	change(m)
	n.notes.Store(&m)
}

func cloned[T any](v T) T {
	var out T
	if raw, err := json.Marshal(v); err != nil || json.Unmarshal(raw, &out) != nil {
		return v
	}
	return out
}
