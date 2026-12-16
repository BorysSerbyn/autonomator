package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

type StateChange interface {
	Apply(a *App) error
}

var stateChanges []StateChange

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
