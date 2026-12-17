package engine

import (
	"context"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type heldState struct {
	g    *graph
	keep func(a *App, c StateChange) error
}

var helds sync.Map

func (a *App) state() *heldState {
	if st := a.kept(); st != nil {
		return st
	}
	panic("only the daemon holds the objects: anything else asks it")
}

func (a *App) loadState() *heldState {
	st := a.savedState()
	st.g.load(a)
	return st
}

func (a *App) savedState() *heldState {
	g := newGraph()
	s, err := atomicfile.ReadStates(a.Layout.State())
	if err != nil {
		logf("state: %v", err)
	}
	g.saved = s
	g.on.Store(a)
	g.install()
	return &heldState{g: g}
}

func (a *App) kept() *heldState {
	if !a.keeps {
		return nil
	}
	if st, ok := helds.Load(a.Layout.Data()); ok && st.(*heldState).keep != nil {
		return st.(*heldState)
	}
	return nil
}

func (a *App) held() *graph { return a.state().g }

func (a *App) keepState(keep func(a *App, c StateChange) error) (undo func()) {
	was, had := helds.Load(a.Layout.Data())
	st := a.loadState()
	st.keep = keep
	a.keeps = true
	helds.Store(a.Layout.Data(), st)
	return func() {
		if had {
			helds.Store(a.Layout.Data(), was)
		} else {
			helds.Delete(a.Layout.Data())
		}
	}
}

func (st *heldState) save() error {
	g := st.g
	g.mu.Lock()
	values := map[string]any{}
	for key, raw := range g.saved {
		values[key] = raw
	}
	for key, n := range g.kept {
		if sv, ok := n.(saver); ok {
			delete(values, key)
			if v := sv.saved(); v != nil {
				values[key] = v
			}
		}
	}
	g.mu.Unlock()
	return atomicfile.Save(g.current().Layout.State(), values)
}

type trustAsked struct{}

func (*trustAsked) answer(_ context.Context, g *graph) (any, error) {
	out := map[string]trust.Record{}
	for _, o := range g.owners() {
		if r := o.own().trusted.Load(); r != nil {
			out[o.Name()] = cloned(*r)
		}
	}
	return out, nil
}

func (a *App) trustRecords() (map[string]trust.Record, error) {
	return answered[map[string]trust.Record](a, &trustAsked{})
}
