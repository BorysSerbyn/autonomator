package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func appRecordsInState(a *App, _ secrets.Store) error {
	dir := filepath.Join(a.Layout.Locks(), "apps")
	held, _ := os.ReadDir(dir)
	if len(held) == 0 {
		return nil
	}
	if filelock.Held(a.Layout.DaemonLock()) {
		return leftAsIs(fmt.Errorf("%s: left for the daemon, which moves it when it next starts", dir))
	}
	st := a.savedState()
	for _, e := range held {
		raw, err := os.ReadFile(filepath.Join(dir, e.Name(), "closed"))
		if err != nil {
			continue
		}
		closed := &closedApp{WasRunning: string(raw) == "was running"}
		failed := filepath.Join(dir, e.Name(), "reopen-failed")
		if info, err := os.Stat(failed); err == nil {
			text, _ := os.ReadFile(failed)
			var why said.Text
			if json.Unmarshal(text, &why) != nil || why.IsZero() {
				why = said.T(string(text))
			}
			closed.ReopenFailed = &reopenFailure{Why: why, At: info.ModTime()}
		}
		st.g.externalApp(e.Name()).closed.CompareAndSwap(nil, closed)
	}
	if err := st.save(); err != nil {
		return err
	}
	var errs []error
	for _, e := range held {
		errs = append(errs, os.RemoveAll(filepath.Join(dir, e.Name())))
	}
	return errors.Join(append(errs, removeIfThere(dir))...)
}
