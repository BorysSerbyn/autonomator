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
)

const (
	savingEvery = time.Second
	savingRetry = time.Minute
)

func keepStateFile(o savedThing) func(a *App) task {
	return func(a *App) task {
		if _, differs, err := a.graph.unsaved(o.Key()); err == nil && !differs {
			return task{}
		}
		return task{do: func(context.Context) error {
			if err := a.graph.saveState(o.Key()); err != nil {
				return fmt.Errorf("what the daemon keeps of it is lost if it stops: %w", err)
			}
			return nil
		}}
	}
}

func deleteGoneStateFiles(a *App) task {
	kept := a.graph.savedKeys()
	gone := slices.DeleteFunc(a.Layout.savedKeys(), func(key string) bool { return kept[key] })
	if len(gone) == 0 {
		return task{}
	}
	return task{do: func(context.Context) error {
		var errs []error
		for _, key := range gone {
			errs = append(errs, a.graph.saveState(key))
		}
		return errors.Join(errs...)
	}}
}

func (g *graph) unsaved(key string) (is []byte, differs bool, err error) {
	is, err = g.toSave(key)
	if err != nil {
		return nil, false, err
	}
	was, unread := os.ReadFile(g.app.Layout.StateOf(key))
	if is == nil {
		return nil, !errors.Is(unread, fs.ErrNotExist), nil
	}
	return is, unread != nil || !bytes.Equal(was, is), nil
}

func (g *graph) saveState(key string) error {
	g.saving.Lock()
	defer g.saving.Unlock()
	is, differs, err := g.unsaved(key)
	if err != nil || !differs {
		return err
	}
	return g.writeState(key, is)
}

func (g *graph) writeState(key string, is []byte) error {
	path := g.app.Layout.StateOf(key)
	if err := g.keepsWhatCantBeRead(key, path, is != nil); err != nil {
		return err
	}
	if is != nil {
		return atomicfile.Write(path, is)
	}
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (g *graph) keepsWhatCantBeRead(key, path string, stays bool) error {
	was, why := os.ReadFile(path)
	if errors.Is(why, fs.ErrNotExist) {
		return nil
	}
	read := why == nil
	if read {
		why = g.readsAs(key, was)
	}
	if why == nil {
		return nil
	}
	l := g.app.Layout
	return l.setAside(path, read && stays, l.called(path)+" couldn't be read, so it starts afresh: "+why.Error())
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
