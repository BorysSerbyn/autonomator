package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func gapMarksInState(a *App, _ secrets.Store) error {
	var files []string
	for _, folder := range []string{"dismissed", "backfilled"} {
		found, _ := filepath.Glob(filepath.Join(a.Layout.in(folder), "*.json"))
		files = append(files, found...)
	}
	if len(files) == 0 {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the gaps' dismissed and backfilled times: %w", err))
	}
	var moved []string
	var left []error
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err == nil {
			err = g.markGaps("automation:"+strings.TrimSuffix(filepath.Base(path), ".json"), filepath.Base(filepath.Dir(path)), raw)
		}
		if err != nil {
			left = append(left, leftAsIs(fmt.Errorf("%s: %w", path, err)))
			continue
		}
		moved = append(moved, path)
	}
	for _, path := range moved {
		if err := os.Remove(path); err != nil {
			left = append(left, err)
		}
	}
	for _, folder := range []string{"dismissed", "backfilled"} {
		_ = os.Remove(a.Layout.in(folder))
	}
	return errors.Join(left...)
}

func (g *graph) markGaps(key, field string, marks json.RawMessage) error {
	return g.changesSaved(func(_ state.Write, is atomicfile.States) (err error) {
		entry := map[string]json.RawMessage{}
		if raw := is[key]; len(raw) > 0 {
			if err := json.Unmarshal(raw, &entry); err != nil {
				return err
			}
		}
		entry[field] = marks
		is[key], err = json.Marshal(entry)
		return err
	})
}
