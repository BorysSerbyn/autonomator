package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
)

const (
	savingEvery = time.Second
	savingRetry = time.Minute
)

func keepStateFile(o UserDefined) acting {
	return func(_ context.Context, a *App, d dispatch.Due) error {
		if written, err := os.Stat(a.Layout.StateOf(o.Key())); err == nil {
			if left := savingEvery - time.Since(written.ModTime()); left > 0 && left <= savingEvery {
				d.Again(left)
				return nil
			}
		}
		if err := a.graph.saveState(o.Key()); err != nil {
			d.Again(savingRetry)
			return fmt.Errorf("what the daemon keeps of it is lost if it stops: %w", err)
		}
		return nil
	}
}

func deleteGoneStateFiles(_ context.Context, a *App, d dispatch.Due) error {
	kept := a.graph.savedKeys()
	var errs []error
	for _, key := range a.Layout.savedKeys() {
		if !kept[key] {
			errs = append(errs, a.graph.saveState(key))
		}
	}
	err := errors.Join(errs...)
	if err != nil {
		d.Again(savingRetry)
	}
	return err
}

func (g *graph) saveState(key string) error {
	g.saving.Lock()
	defer g.saving.Unlock()
	is, err := g.toSave(key)
	if err != nil {
		return err
	}
	path := g.app.Layout.StateOf(key)
	was, unread := os.ReadFile(path)
	switch {
	case is == nil && errors.Is(unread, fs.ErrNotExist), is != nil && unread == nil && bytes.Equal(was, is):
		return nil
	case is == nil:
		return os.Remove(path)
	}
	return atomicfile.Write(path, is)
}

func (g *graph) saveEach() map[string]error {
	keys := g.savedKeys()
	for _, key := range g.app.Layout.savedKeys() {
		keys[key] = true
	}
	failed := map[string]error{}
	for key := range keys {
		if err := g.saveState(key); err != nil {
			failed[key] = err
		}
	}
	return failed
}

func (g *graph) save() error {
	failed := g.saveEach()
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(failed)) {
		errs = append(errs, failed[key])
	}
	return errors.Join(errs...)
}

func (g *graph) savedAtStop() {
	if err := g.save(); err != nil {
		logf("what the daemon keeps can't all be saved as it stops: %v", err)
	}
}
