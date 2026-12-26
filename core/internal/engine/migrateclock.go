package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerClockKey = "stream:the clock"

func clockInState(a *App, _ secrets.Store) error {
	path := a.Layout.in("scheduler-state.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var old struct {
		Version  int                          `json:"version"`
		Ticked   *time.Time                   `json:"ticked"`
		Back     *time.Time                   `json:"back"`
		Routines map[string]map[string]string `json:"routines"`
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
	marks := map[string]occurrence.Place{}
	for hook := range old.Routines {
		m := marks[hook]
		m.Expected, m.Heard = at(hook, "expected"), at(hook, "heard")
		marks[hook] = m
	}
	var edits []error
	for hook, m := range marks {
		if !a.Layout.isAThing(Hooks.key(hook)) {
			continue
		}
		edits = append(edits, g.edit(Hooks.key(hook), func(raw json.RawMessage) (json.RawMessage, error) {
			entry := atomicfile.States{}
			if len(raw) > 0 && string(raw) != "null" {
				if err := json.Unmarshal(raw, &entry); err != nil {
					return nil, err
				}
			}
			var err error
			if entry["clock"], err = json.Marshal(m); err != nil {
				return nil, err
			}
			return json.Marshal(entry)
		}))
	}
	if err := errors.Join(edits...); err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", path, err))
	}
	if err := g.save(); err != nil {
		return err
	}
	states, err := a.Layout.readFormerState()
	if err != nil {
		return leftAsIs(err)
	}
	if states[formerClockKey], err = json.Marshal(struct{ Ticked, Back *time.Time }{old.Ticked, old.Back}); err != nil {
		return err
	}
	if err := a.Layout.writeFormerState(states); err != nil {
		return err
	}
	return os.Remove(path)
}
