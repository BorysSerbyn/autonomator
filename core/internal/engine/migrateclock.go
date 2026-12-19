package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func clockInState(a *App, _ secrets.Store) error {
	path := a.Layout.in("scheduler-state.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var old struct {
		Version  int                              `json:"version"`
		Ticked   *time.Time                       `json:"ticked"`
		Back     *time.Time                       `json:"back"`
		Routines map[string]map[string]string     `json:"routines"`
		On       map[string]*occurrence.Listening `json:"on"`
	}
	if err == nil {
		err = json.Unmarshal(raw, &old)
	}
	if err == nil && old.Version != 2 {
		err = fmt.Errorf("unknown state version %d", old.Version)
	}
	if err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	at := func(hook, key string) *time.Time {
		t, err := time.Parse(time.RFC3339Nano, old.Routines[hook][key])
		if err != nil {
			return nil
		}
		return &t
	}
	marks := map[string]clock.Marks{}
	for hook := range old.Routines {
		m := marks[hook]
		m.Handled, m.Expected, m.Heard = at(hook, "schedule"), at(hook, "expected"), at(hook, "heard")
		marks[hook] = m
	}
	for hook, l := range old.On {
		m := marks[hook]
		m.Listening = l
		marks[hook] = m
	}
	edits := []error{g.edit(statustree.Key(&appNode{}), func(raw json.RawMessage) (json.RawMessage, error) {
		var saved savedApp
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &saved); err != nil {
				return nil, err
			}
		}
		saved.Clock = clock.State{Ticked: old.Ticked, Back: old.Back}
		return json.Marshal(saved)
	})}
	for hook, m := range marks {
		edits = append(edits, g.mark(hook, m))
	}
	if err := errors.Join(edits...); err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	if err := g.save(); err != nil {
		return err
	}
	return os.Remove(path)
}
