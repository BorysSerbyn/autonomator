package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func gapMarksInState(a *App, _ secrets.Store) error {
	read := map[string]func(raw []byte) (gapMarks, error){
		"dismissed":  func(raw []byte) (m gapMarks, err error) { return m, json.Unmarshal(raw, &m.Dismissed) },
		"backfilled": func(raw []byte) (m gapMarks, err error) { return m, json.Unmarshal(raw, &m.Backfilled) },
	}
	var files []string
	for folder := range read {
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
		var marks gapMarks
		raw, err := os.ReadFile(path)
		if err == nil {
			marks, err = read[filepath.Base(filepath.Dir(path))](raw)
		}
		if err == nil {
			err = g.edit(automationKey(strings.TrimSuffix(filepath.Base(path), ".json")), func(raw json.RawMessage) (json.RawMessage, error) {
				var saved savedAutomation
				if len(raw) > 0 {
					if err := json.Unmarshal(raw, &saved); err != nil {
						return nil, err
					}
				}
				saved.gapMarks = saved.with(marks)
				return json.Marshal(saved)
			})
		}
		if err != nil {
			left = append(left, leftAsIs(fmt.Errorf("%s: %w", path, err)))
			continue
		}
		moved = append(moved, path)
	}
	if err := g.save(); err != nil {
		return err
	}
	for _, path := range moved {
		if err := os.Remove(path); err != nil {
			left = append(left, err)
		}
	}
	for folder := range read {
		_ = os.Remove(a.Layout.in(folder))
	}
	return errors.Join(left...)
}
