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
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

const (
	savingEvery = time.Second
	savingRetry = time.Minute
)

func keepStateFile(o savedThing) func() looper.Job {
	g := o.tendedBy().g
	return func() looper.Job {
		if _, differs, err := g.unsaved(o.Key()); err == nil && !differs {
			return looper.Job{}
		}
		return looper.Do(func(context.Context) error {
			if err := g.saveState(o.Key()); err != nil {
				return fmt.Errorf("what the daemon keeps of it is lost if it stops: %w", err)
			}
			return nil
		})
	}
}

func (n *dataFolder) deleteGoneStateFiles() looper.Job {
	kept := n.g.savedKeys()
	gone := slices.DeleteFunc(n.g.app.Layout.savedKeys(), func(key string) bool { return kept[key] })
	if len(gone) == 0 {
		return looper.Job{}
	}
	return looper.Do(func(context.Context) error {
		var errs []error
		for _, key := range gone {
			errs = append(errs, n.g.saveState(key))
		}
		return errors.Join(errs...)
	})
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

type savedAtOnce interface{ savedIn() (key string) }

func (g *graph) appliesAndSaves(ctx context.Context, m Mutation) error {
	if err := g.appliesAndSettles(ctx, m); err != nil {
		return err
	}
	if s, is := m.(savedAtOnce); is {
		return g.saveState(s.savedIn())
	}
	return nil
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
