package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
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
		n := keep(g, &ExternalApp{name: e.Name()})
		n.closed.CompareAndSwap(nil, &closedApp{WasRunning: string(raw) == "was running"})
		failed := filepath.Join(dir, e.Name(), "reopen-failed")
		if info, err := os.Stat(failed); err == nil {
			text, _ := os.ReadFile(failed)
			var why said.Text
			if json.Unmarshal(text, &why) != nil || why.IsZero() {
				why = said.T(string(text))
			}
			n.openFailed.CompareAndSwap(nil, &openFailure{Why: why, At: info.ModTime()})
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
