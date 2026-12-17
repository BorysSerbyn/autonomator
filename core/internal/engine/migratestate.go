package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func oneStateFile(a *App, _ secrets.Store) error {
	st, running := a.loadState(), filelock.Held(a.Layout.DaemonLock())
	var moved []string
	var failed []error
	move := func(path string, into func(raw []byte) error) {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		if err == nil && running {
			err = errors.New("left for the daemon, which moves it when it next starts")
		}
		if err == nil {
			err = into(raw)
		}
		if err != nil {
			failed = append(failed, leftAsIs(fmt.Errorf("%s: %w", path, err)))
			return
		}
		moved = append(moved, path, path+".lock")
	}
	move(a.Layout.RunFacts(), func(raw []byte) error {
		return intoOwners(raw, "hooks", st.g, func(o owner, r runstatus.Ran) {
			if x, ok := o.(*automation); ok {
				x.changeRuns(func(had *runstatus.Ran) {
					if *had == (runstatus.Ran{}) {
						*had = r
					}
				})
			}
		})
	})
	move(a.Layout.Trust(), func(raw []byte) error {
		return intoOwners(raw, "routines", st.g, func(o owner, r trust.Record) {
			o.own().trusted.CompareAndSwap(nil, &r)
		})
	})
	move(a.Layout.Statuses(), func(raw []byte) error {
		var told statuses
		if err := json.Unmarshal(raw, &told); err != nil {
			return err
		}
		st.verdicts.told.CompareAndSwap(nil, &told)
		return nil
	})
	copies, _ := filepath.Glob(a.Layout.RemoteNotifications("*"))
	for _, path := range copies {
		move(path, func([]byte) error { return nil })
	}
	move(a.Layout.Notifications(), func(raw []byte) error {
		var f notifications.File
		if err := json.Unmarshal(raw, &f); err != nil {
			return err
		}
		if len(st.g.notes().own().Notifications) == 0 {
			st.g.notes().notes.Store(&f)
		}
		return nil
	})
	if len(moved) == 0 {
		return errors.Join(failed...)
	}
	if err := st.save(); err != nil {
		return err
	}
	for _, path := range moved {
		failed = append(failed, removeIfThere(path))
	}
	return errors.Join(failed...)
}

func intoOwners[T any](raw []byte, field string, g *graph, put func(o owner, v T)) error {
	var file map[string]json.RawMessage
	if err := json.Unmarshal(raw, &file); err != nil {
		return err
	}
	var old map[string]T
	if f, ok := file[field]; ok {
		if err := json.Unmarshal(f, &old); err != nil {
			return err
		}
	}
	for name, v := range old {
		if o, err := g.owner(name); err == nil {
			put(o, v)
		}
	}
	return nil
}

func removeIfThere(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
