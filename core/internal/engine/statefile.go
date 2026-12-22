package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type stateFile struct {
	kindless
	saver *Actuator
}

func (*stateFile) Name() string                { return "state" }
func (*stateFile) Verdict() statustree.Verdict { return statustree.Verdict{} }
func (n *stateFile) Below() []statustree.Node  { return brought(n.saver) }
func (n *stateFile) components() []hookOwner   { return []hookOwner{n.saver} }

func (g *graph) stateFile() *stateFile {
	n, _ := known(g, &stateFile{})
	return n
}

const keepingStateFile = "keep the state files in line"

var (
	savingEvery = time.Second
	savingRetry = time.Minute
)

func (n *stateFile) bring(g *graph) {
	var c stateCopy
	n.saver = g.actuator(keepingStateFile, anyChange, said.Text{}, func(_ context.Context, d dispatch.Due) error {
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
	if g.unconverted != nil {
		return g.unconverted
	}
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
	for _, f := range files {
		delete(was, f.path)
		if why := refused[f.path]; why != nil {
			errs = append(errs, why)
			continue
		}
		if bytes.Equal(f.raw, c.written[f.path]) {
			continue
		}
		if err := atomicfile.Write(f.path, f.raw); err != nil {
			errs = append(errs, err)
			continue
		}
		c.written[f.path] = f.raw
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
	if raw, err := os.ReadFile(l.State()); err == nil {
		out[l.State()] = raw
	}
	return out
}

func (g *graph) savedAtStop() {
	h := g.stateFile().saver.hook
	if err := g.runOwn(context.Background(), g.stateFile().saver, h, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now())}); err != nil {
		logf("%s: %v", h.Name, err)
	}
}

func (n *stateFile) Key() string { return n.Name() }
