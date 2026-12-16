package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type StateChange interface {
	Apply(a *App) error
}

var stateChanges = []StateChange{&ranRun{}, &foundGaps{}, &catchingUp{}, &healthReset{}, &trusted{}, &trustForgotten{}}

const (
	runsKey  = "runs:"
	trustKey = "trust:"
)

type ranRun struct {
	Name string
	Run  runstatus.Run
}

func (c *ranRun) Apply(a *App) error {
	return a.ran(c.Name, func(r *runstatus.Ran) { r.LastRun = &c.Run })
}

type foundGaps struct {
	Name string
	Gaps []runstatus.Gap
}

func (c *foundGaps) Apply(a *App) error {
	return a.ran(c.Name, func(r *runstatus.Ran) { r.Gaps, r.OldestGap = runstatus.GapsOf(c.Gaps) })
}

type catchingUp struct {
	Name       string
	CatchingUp *runstatus.CatchingUp
}

func (c *catchingUp) Apply(a *App) error {
	return a.ran(c.Name, func(r *runstatus.Ran) { r.CatchingUp = c.CatchingUp })
}

type healthReset struct {
	Names []string
	At    time.Time
}

func (c *healthReset) Apply(a *App) error {
	for _, name := range c.Names {
		if err := a.ran(name, func(r *runstatus.Ran) { r.HealthResetAt = &c.At }); err != nil {
			return err
		}
	}
	return nil
}

type trusted struct {
	Approvals map[string]trust.Approval
	At        time.Time
}

func (c *trusted) Apply(a *App) error {
	records := map[string]trust.Record{}
	for name, ap := range c.Approvals {
		records[trustKey+name] = trust.Record{Approval: ap.Normalized(), TrustedAt: c.At}
	}
	return atomicfile.Save(a.Layout.State(), records)
}

type trustForgotten struct{ Name string }

func (c *trustForgotten) Apply(a *App) error {
	return atomicfile.Forget(a.Layout.State(), trustKey+c.Name)
}

func (a *App) ran(name string, change func(*runstatus.Ran)) error {
	s, err := atomicfile.ReadStates(a.Layout.State())
	if err != nil {
		return err
	}
	r, err := atomicfile.Load[runstatus.Ran](s, runsKey+name)
	if err != nil {
		return err
	}
	change(&r)
	return atomicfile.Save(a.Layout.State(), map[string]runstatus.Ran{runsKey + name: r})
}

var applying sync.Mutex

func applyHere(a *App, c StateChange) error {
	applying.Lock()
	defer applying.Unlock()
	return c.Apply(a)
}

func (a *App) OwnState() {
	a.keeper = func(c StateChange) error {
		if err := applyHere(a, c); err != nil {
			return err
		}
		return a.statusChanged()
	}
}

var sendChange func(a *App, c StateChange) error

func (a *App) change(c StateChange) error {
	if a.keeper != nil {
		return a.keeper(c)
	}
	return sendChange(a, c)
}

func changeKind(c StateChange) string { return reflect.TypeOf(c).Elem().Name() }

func changeOf(args map[string]any) (StateChange, error) {
	kind, _ := args["kind"].(string)
	for _, c := range stateChanges {
		if changeKind(c) == kind {
			made := reflect.New(reflect.TypeOf(c).Elem()).Interface().(StateChange)
			raw, err := json.Marshal(args["change"])
			if err != nil {
				return nil, err
			}
			return made, json.Unmarshal(raw, made)
		}
	}
	return nil, fmt.Errorf("the scheduler doesn't know the change %q", kind)
}

func (a *App) states() (atomicfile.States, error) { return atomicfile.ReadStates(a.Layout.State()) }

func (a *App) RunFacts() (*runstatus.Facts, error) {
	s, err := a.states()
	if err != nil {
		return nil, err
	}
	f := &runstatus.Facts{Hooks: map[string]runstatus.Ran{}}
	for _, key := range s.Keys(runsKey) {
		if f.Hooks[strings.TrimPrefix(key, runsKey)], err = atomicfile.Load[runstatus.Ran](s, key); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func (a *App) trustRecords() (map[string]trust.Record, error) {
	s, err := a.states()
	if err != nil {
		return nil, err
	}
	out := map[string]trust.Record{}
	for _, key := range s.Keys(trustKey) {
		if out[strings.TrimPrefix(key, trustKey)], err = atomicfile.Load[trust.Record](s, key); err != nil {
			return nil, err
		}
	}
	return out, nil
}
