package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type saver interface {
	saved() any
	restore(s atomicfile.States, key string) error
}

const verdictsKey = "verdicts"

type heldState struct {
	g        *graph
	verdicts lastVerdicts
	keep     func(a *App, c StateChange) error
}

var helds sync.Map

func (a *App) state() *heldState {
	if st := a.kept(); st != nil {
		return st
	}
	panic("only the scheduler holds the objects: anything else asks it")
}

func (a *App) loadState() *heldState {
	st := &heldState{g: newGraph().load(a)}
	if err := st.restore(); err != nil {
		logf("state: %v", err)
	}
	return st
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

func (st *heldState) savers() map[string]saver {
	st.g.mu.Lock()
	defer st.g.mu.Unlock()
	out := map[string]saver{verdictsKey: &st.verdicts}
	for key, n := range st.g.kept {
		if sv, ok := n.(saver); ok && st.g.installed[key] {
			out[key] = sv
		}
	}
	return out
}

func (st *heldState) restore() error {
	s, err := atomicfile.ReadStates(st.g.current().Layout.State())
	if err != nil {
		return err
	}
	var errs []error
	for key, sv := range st.savers() {
		if err := sv.restore(s, key); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
		}
	}
	return errors.Join(errs...)
}

func (st *heldState) save() error {
	values := map[string]any{}
	for key, sv := range st.savers() {
		if v := sv.saved(); v != nil {
			values[key] = v
		}
	}
	return atomicfile.Save(st.g.current().Layout.State(), values)
}

type lastVerdicts struct{ told atomic.Pointer[statuses] }

func (v *lastVerdicts) saved() any {
	if s := v.told.Load(); s != nil {
		return s
	}
	return nil
}

func (v *lastVerdicts) restore(s atomicfile.States, key string) error {
	if _, ok := s[key]; !ok {
		return nil
	}
	told, err := atomicfile.Load[statuses](s, key)
	v.told.Store(&told)
	return err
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

type runsAsked struct{}

func (*runsAsked) answer(_ context.Context, g *graph) (any, error) { return g.runs(), nil }

func (g *graph) runs() *runstatus.Facts {
	f := &runstatus.Facts{Hooks: map[string]runstatus.Ran{}}
	for _, o := range g.owners() {
		if r := o.own().ran.Load(); r != nil {
			f.Hooks[o.Name()] = cloned(*r)
		}
	}
	return f
}

func (a *App) RunFacts() (*runstatus.Facts, error) {
	return answered[*runstatus.Facts](a, &runsAsked{})
}

type statuses struct {
	Nodes map[string]nodeStatus `json:"nodes"`
}

type nodeStatus struct {
	Health   runstatus.Health `json:"health"`
	Problems []string         `json:"problems,omitempty"`
	Red      bool             `json:"red,omitempty"`
	Told     bool             `json:"told,omitempty"`
}
