package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func gapMarksInState(a *App, _ secrets.Store) error {
	valid := map[string]func(raw []byte) error{
		"dismissed":  func(raw []byte) error { return json.Unmarshal(raw, new(map[string]time.Time)) },
		"backfilled": func(raw []byte) error { return json.Unmarshal(raw, new([]time.Time)) },
	}
	var files []string
	for folder := range valid {
		found, _ := filepath.Glob(filepath.Join(a.Layout.in(folder), "*.json"))
		files = append(files, found...)
	}
	if len(files) == 0 {
		return nil
	}
	if filelock.Held(a.Layout.DaemonLock()) {
		return leftAsIs(errors.New("the gaps' dismissed and backfilled times: left for the daemon to hold once it next starts"))
	}
	states, err := atomicfile.ReadStates(a.Layout.State())
	if err != nil {
		return err
	}
	var moved []string
	var left []error
	for _, path := range files {
		field := filepath.Base(filepath.Dir(path))
		raw, err := os.ReadFile(path)
		if err == nil {
			err = valid[field](raw)
		}
		if err != nil {
			left = append(left, leftAsIs(fmt.Errorf("%s: %w", path, err)))
			continue
		}
		key := automationKey(strings.TrimSuffix(filepath.Base(path), ".json"))
		saved := map[string]json.RawMessage{}
		_ = json.Unmarshal(states[key], &saved)
		if saved == nil {
			saved = map[string]json.RawMessage{}
		}
		if saved[field] == nil {
			saved[field] = raw
		}
		if states[key], err = json.Marshal(saved); err != nil {
			return err
		}
		moved = append(moved, path)
	}
	if err := atomicfile.Save(a.Layout.State(), states); err != nil {
		return err
	}
	for _, path := range moved {
		if err := os.Remove(path); err != nil {
			left = append(left, err)
		}
	}
	for folder := range valid {
		_ = os.Remove(a.Layout.in(folder))
	}
	return errors.Join(left...)
}
