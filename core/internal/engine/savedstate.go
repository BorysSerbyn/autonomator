package engine

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func graphFrom(a *App) *graph { return newGraph().readSaved(a) }

func (g *graph) readSaved(a *App) *graph {
	s, err := atomicfile.ReadStates(a.Layout.State())
	if err != nil {
		logf("state: %v", err)
	}
	g.mu.Lock()
	g.kept, g.installed, g.saved, g.written = map[string]Node{}, map[string]bool{}, s, nil
	g.mu.Unlock()
	g.on.Store(a)
	g.install()
	return g
}

func (g *graph) save() error {
	g.mu.Lock()
	values := map[string]any{}
	for key, raw := range g.saved {
		values[key] = raw
	}
	for key, n := range g.kept {
		if sv, ok := n.(saver); ok {
			delete(values, key)
			if v := sv.saved(); v != nil {
				values[key] = v
			}
		}
	}
	g.mu.Unlock()
	b, err := json.MarshalIndent(values, "", "  ")
	if err != nil || bytes.Equal(b, g.written) {
		return err
	}
	if err := atomicfile.Write(g.current().Layout.State(), b); err != nil {
		return err
	}
	g.written = b
	return nil
}

func (g *graph) edit(key string, change func(saved json.RawMessage) (json.RawMessage, error)) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	raw := g.saved[key]
	sv, kept := g.kept[key].(saver)
	if kept {
		var err error
		if raw, err = json.Marshal(sv.saved()); err != nil {
			return err
		}
	}
	raw, err := change(raw)
	if err != nil {
		return err
	}
	if g.saved == nil {
		g.saved = atomicfile.States{}
	}
	g.saved[key] = raw
	if kept {
		return sv.restore(g.saved, key)
	}
	return nil
}

type trustAsked struct{}

func (*trustAsked) answer(_ context.Context, g *graph) (any, error) {
	out := map[string]trust.Record{}
	for _, o := range installed[owner](g) {
		if r := o.own().trusted.Load(); r != nil {
			out[o.Name()] = cloned(*r)
		}
	}
	return out, nil
}

func (a *App) trustRecords() (map[string]trust.Record, error) {
	return answered[map[string]trust.Record](a, &trustAsked{})
}
