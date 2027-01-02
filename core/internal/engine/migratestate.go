package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func oneStateFile(a *App, _ secrets.Store) error {
	g, held := a.state()
	var moved []string
	var failed []error
	move := func(path string, into func(raw []byte) error) {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		if err == nil {
			err = held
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
	move(a.Layout.formerRunFacts(), func([]byte) error { return nil })
	move(a.Layout.formerTrust(), func(raw []byte) error {
		return intoOwners(raw, "routines", g, func(w state.Write, o needsTrust, r trust.Record) {
			if in := o.installed(); in.trusted.Load() == nil {
				in.trusted.Store(w, &r)
			}
		})
	})
	copies, _ := filepath.Glob(a.Layout.formerRemoteNotifications("*"))
	for _, path := range append(copies, a.Layout.formerStatuses()) {
		move(path, func([]byte) error { return nil })
	}
	move(a.Layout.formerNotifications(), func(raw []byte) error {
		var f struct {
			Notifications []formerNotification `json:"notifications"`
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			return err
		}
		return moveToTheTool(g, f.Notifications)
	})
	if len(moved) == 0 {
		return errors.Join(failed...)
	}
	if err := g.save(); err != nil {
		return err
	}
	for _, path := range moved {
		failed = append(failed, removeIfThere(path))
	}
	return errors.Join(failed...)
}

func intoOwners[T any](raw []byte, field string, g *graph, put func(w state.Write, o needsTrust, v T)) error {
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
	return g.writer.apply(migrated(func(w state.Write) error {
		for name, v := range old {
			if o := g.installedOwner(name); o != nil {
				put(w, o, v)
			}
		}
		return nil
	}))
}

func removeIfThere(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
