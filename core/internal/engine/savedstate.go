package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

func (g *graph) readSaved(a *App) *graph {
	s, err := atomicfile.ReadStates(a.Layout.State())
	g.mu.Lock()
	g.kept, g.installed, g.saved, g.written, g.refused = map[string]statustree.Node{}, map[string]bool{}, s, nil, nil
	if err != nil {
		g.refused = a.Layout.setAside(a.Layout.State(), false, "state.json couldn't be read, so nothing it held is loaded: "+err.Error())
	}
	g.mu.Unlock()
	g.on.Store(a)
	_ = g.install()
	return g
}

func (g *graph) save() error {
	g.mu.Lock()
	if len(g.unreadable) > 0 && g.refused == nil {
		l := g.current().Layout
		g.refused = l.setAside(l.State(), true, "state.json's "+strings.Join(g.unreadable, "; ")+", so each was started afresh")
	}
	g.unreadable = nil
	if g.refused != nil {
		g.mu.Unlock()
		return g.refused
	}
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

func fileThere(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

type setAside struct {
	What string `json:"what"`
}

func (l Layout) SetAside() string { return l.in("set-aside.json") }

func (l Layout) setAside(path string, copied bool, what string) error {
	kept, err := atomicfile.SetAside(path, copied)
	if err != nil {
		return fmt.Errorf("%s; and it couldn't be set aside, so it isn't written over: %w", what, err)
	}
	logf("%s; it's kept as %s", what, kept)
	err = atomicfile.UpdateJSON(l.SetAside(), readSetAside, func(m map[string]setAside) error {
		m[filepath.Base(kept)] = setAside{What: what}
		return nil
	})
	if err != nil {
		logf("%s: %v", l.SetAside(), err)
	}
	return nil
}

func readSetAside(path string) (map[string]setAside, error) {
	m := map[string]setAside{}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	return m, json.Unmarshal(b, &m)
}

func (l Layout) setAsideKept() []string {
	m, err := readSetAside(l.SetAside())
	if err != nil {
		return []string{"what was set aside can't be listed: " + err.Error()}
	}
	var out []string
	for _, kept := range slices.Sorted(maps.Keys(m)) {
		if path := l.in(kept); fileThere(path) {
			out = append(out, m[kept].What+"; it's kept as "+path)
		}
	}
	return out
}
