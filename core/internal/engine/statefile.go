package engine

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type stateFile struct {
	kindless
	saver *Actuator
}

func (*stateFile) Name() string                { return "state" }
func (*stateFile) Problems() []problem.Problem { return nil }
func (n *stateFile) Below() []statustree.Node  { return brought(n.saver) }
func (n *stateFile) components() []hookOwner   { return []hookOwner{n.saver} }

func (g *graph) stateFile() *stateFile {
	n, _ := known(g, &stateFile{})
	return n
}

const keepingStateFile = "keep state.json in line"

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
	written []byte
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
	g.loop.mu.Lock()
	b, err := g.toSave()
	g.loop.mu.Unlock()
	if err == nil && (atStop || !bytes.Equal(b, c.written)) {
		if err = atomicfile.Write(g.app.Layout.State(), b); err == nil {
			c.written = b
		}
	}
	if err != nil {
		err = fmt.Errorf("what the daemon keeps is lost if it stops: %w", err)
		d.Again(savingRetry)
	}
	c.failed = err
	return err
}

func (g *graph) savedAtStop() {
	h := g.stateFile().saver.hook
	if _, err := g.runOwn(context.Background(), g.stateFile().saver, h, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now())}); err != nil {
		logf("%s: %v", h.Name, err)
	}
}

func (n *stateFile) Key() string { return n.Name() }
