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
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const keepingStateFiles = "keep the state files in line"

var (
	savingEvery = time.Second
	savingRetry = time.Minute
)

func (g *graph) savesState() *Actuator {
	var c stateCopy
	return g.actuator(keepingStateFiles, anyChange, said.Text{}, func(_ context.Context, d dispatch.Due) error {
		return c.keep(g, d)
	})
}

type stateCopy struct {
	written map[string][]byte
	tried   time.Time
	failed  error
}

func (c *stateCopy) keep(g *graph, d dispatch.Due) error {
	now, atStop := time.Now(), byHand(d)
	if wait := c.tried.Add(savingEvery).Sub(now); wait > 0 && !atStop {
		d.Again(wait)
		return c.failed
	}
	c.tried = now
	if atStop {
		c.written = nil
	}
	err := c.write(g)
	if err != nil {
		err = fmt.Errorf("what the daemon keeps is lost if it stops: %w", err)
		d.Again(savingRetry)
	}
	c.failed = err
	return err
}

func (g *graph) save() error { return new(stateCopy).write(g) }

func (c *stateCopy) write(g *graph) error {
	l := g.app.Layout
	g.loop.mu.Lock()
	files, refused, err := g.toSave()
	g.loop.mu.Unlock()
	if err != nil {
		return err
	}
	if c.written == nil {
		c.written = l.onDisk()
	}
	was := maps.Clone(c.written)
	var errs []error
	for _, path := range slices.Sorted(maps.Keys(files)) {
		delete(was, path)
		if why := refused[path]; why != nil {
			errs = append(errs, why)
			continue
		}
		if bytes.Equal(files[path], c.written[path]) {
			continue
		}
		if err := atomicfile.Write(path, files[path]); err != nil {
			errs = append(errs, err)
			continue
		}
		c.written[path] = files[path]
	}
	for path := range was {
		if refused[path] != nil {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		delete(c.written, path)
	}
	return errors.Join(errs...)
}

func (l Layout) onDisk() map[string][]byte {
	out := map[string][]byte{}
	for key, raw := range l.savedOfThings() {
		out[l.StateOf(key)] = raw
	}
	return out
}

func (g *graph) savedAtStop() {
	h := g.hook(keepingStateFiles)
	if err := g.runOwn(context.Background(), g.ownerOf(h), h, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now())}); err != nil {
		logf("%s: %v", h.Name, err)
	}
}
