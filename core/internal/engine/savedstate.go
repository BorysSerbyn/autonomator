package engine

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type stateFile struct {
	kindless
	unsaved atomic.Pointer[string]
}

func (*stateFile) Name() string { return "state" }

func (g *graph) stateFile() *stateFile {
	n, _ := known(g, &stateFile{})
	return n
}

func (n *stateFile) wrote(err error) {
	why := ""
	if err != nil {
		why = err.Error()
	}
	n.unsaved.Store(&why)
}

func (n *stateFile) Problems() []problem.Problem {
	if why := n.unsaved.Load(); why != nil && *why != "" {
		return []problem.Problem{{What: said.T("what the daemon keeps can't be saved to state.json, so it's lost when the daemon stops: " + *why), Severity: problem.Error}}
	}
	return nil
}

func (g *graph) readSaved(a *App) *graph {
	s, err := atomicfile.ReadStates(a.Layout.State())
	g.mu.Lock()
	g.app, g.kept, g.installed, g.saved, g.written, g.refused = a, map[string]statustree.Node{}, map[string]bool{}, s, nil, nil
	if err != nil {
		g.refused = a.Layout.setAside(a.Layout.State(), false, "state.json couldn't be read, so nothing it held is loaded: "+err.Error())
	}
	g.mu.Unlock()
	return g
}

func (g *graph) save() error {
	b, err := g.toSave()
	if err != nil {
		return err
	}
	return g.write(b)
}

func (g *graph) toSave() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.unreadable) > 0 && g.refused == nil {
		l := g.app.Layout
		g.refused = l.setAside(l.State(), true, "state.json's "+strings.Join(g.unreadable, "; ")+", so each was started afresh")
	}
	g.unreadable = nil
	if g.refused != nil {
		return nil, g.refused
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
	return json.MarshalIndent(values, "", "  ")
}

func (g *graph) write(b []byte) error {
	g.writing.Lock()
	defer g.writing.Unlock()
	if bytes.Equal(b, g.written) {
		return nil
	}
	if err := atomicfile.Write(g.app.Layout.State(), b); err != nil {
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

func (l Layout) setAsideWhys() string { return l.in("set-aside.json") }

func (l Layout) setAside(path string, copied bool, what string) error {
	kept, err := atomicfile.SetAside(path, copied)
	if err != nil {
		return fmt.Errorf("%s; and it couldn't be set aside, so it isn't written over: %w", what, err)
	}
	logf("%s; it's kept as %s", what, kept)
	err = atomicfile.UpdateJSON(l.setAsideWhys(), readSetAside, func(whys map[string]string) error {
		whys[filepath.Base(kept)] = what
		return nil
	})
	if err != nil {
		logf("%s: %v", l.setAsideWhys(), err)
	}
	return nil
}

func readSetAside(path string) (map[string]string, error) {
	m := map[string]string{}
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
	whys, _ := readSetAside(l.setAsideWhys())
	kept, _ := filepath.Glob(l.in("*.unreadable-*.json"))
	out := make([]string, len(kept))
	for i, path := range kept {
		file, _, _ := strings.Cut(filepath.Base(path), ".unreadable-")
		out[i] = cmp.Or(whys[filepath.Base(path)], file+".json couldn't be read") + "; it's kept as " + path
	}
	return out
}

func (n *stateFile) Key() string { return n.Name() }
