package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func appRecordsInState(a *App, _ secrets.Store) error {
	dir := filepath.Join(a.Layout.Locks(), "apps")
	held, _ := os.ReadDir(dir)
	if len(held) == 0 {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("%s: %w", dir, err))
	}
	for _, e := range held {
		raw, err := os.ReadFile(filepath.Join(dir, e.Name(), "closed"))
		if err != nil {
			continue
		}
		closed, _ := json.Marshal(closedApp{WasRunning: string(raw) == "was running"})
		if err := g.edit(Apps.key(e.Name()), func(saved json.RawMessage) (json.RawMessage, error) {
			fields := map[string]json.RawMessage{"closed": closed}
			if len(saved) > 0 {
				if err := json.Unmarshal(saved, &fields); err != nil {
					return nil, err
				}
			}
			return json.Marshal(fields)
		}); err != nil {
			return leftAsIs(err)
		}
	}
	if err := g.save(); err != nil {
		return err
	}
	var errs []error
	for _, e := range held {
		errs = append(errs, os.RemoveAll(filepath.Join(dir, e.Name())))
	}
	return errors.Join(append(errs, removeIfThere(dir))...)
}
