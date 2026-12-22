package engine

import (
	"cmp"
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

type savedFile struct {
	path string
	raw  []byte
}

func (l Layout) savedOfThings() map[string][]byte {
	out := map[string][]byte{}
	folders, _ := os.ReadDir(l.in("state"))
	for _, d := range folders {
		files, _ := os.ReadDir(l.in("state", d.Name()))
		for _, f := range files {
			name, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || strings.HasPrefix(name, ".") {
				continue
			}
			if raw, err := os.ReadFile(l.in("state", d.Name(), f.Name())); !errors.Is(err, fs.ErrNotExist) {
				out[strings.TrimSuffix(d.Name(), "s")+":"+name] = raw
			}
		}
	}
	return out
}

func (g *graph) readSaved(a *App, unconverted error) *graph {
	l := a.Layout
	states, err := atomicfile.ReadStates(l.State())
	g.mu.Lock()
	defer g.mu.Unlock()
	g.app, g.kept, g.installed, g.saved, g.things = a, map[string]statustree.Node{}, map[string]bool{}, atomicfile.States{}, atomicfile.States{}
	g.unconverted = unconverted
	g.refused, g.unreadable = map[string]error{}, map[string][]string{}
	if err != nil {
		g.setAside(l.State(), false, "state.json couldn't be read, so nothing it held is loaded: "+err.Error())
	}
	maps.Copy(g.saved, states)
	for key, raw := range l.savedOfThings() {
		if path := l.StateOf(key); json.Unmarshal(raw, new(map[string]json.RawMessage)) != nil {
			g.setAside(path, false, l.called(path)+" couldn't be read, so it starts afresh")
			continue
		}
		g.things[key] = raw
	}
	return g
}

func (g *graph) setAside(path string, copied bool, what string) {
	if err := g.app.Layout.setAside(path, copied, what); err != nil {
		g.refused[path] = err
	}
}

func (g *graph) toSave() (files []savedFile, refused map[string]error, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	l := g.app.Layout
	for path, why := range g.unreadable {
		if g.refused[path] == nil {
			g.setAside(path, true, strings.Join(why, "; ")+", so it starts afresh")
		}
	}
	clear(g.unreadable)
	states, things := map[string]any{}, map[string]any{}
	for key, raw := range g.saved {
		states[key] = raw
	}
	for key, raw := range g.things {
		things[key] = raw
	}
	for key, n := range g.kept {
		sv, ok := n.(saver)
		if !ok {
			continue
		}
		in := states
		if _, thing := n.(statustree.UserDefined); thing {
			in = things
		}
		delete(in, key)
		if v := sv.saved(); v != nil {
			in[key] = v
		}
	}
	for _, key := range slices.Sorted(maps.Keys(things)) {
		raw, merr := json.MarshalIndent(things[key], "", "  ")
		files, err = append(files, savedFile{l.StateOf(key), raw}), errors.Join(err, merr)
	}
	raw, merr := json.MarshalIndent(states, "", "  ")
	return append(files, savedFile{l.State(), raw}), maps.Clone(g.refused), errors.Join(err, merr)
}

func (l Layout) setAsideWhys() string { return l.in("set-aside.json") }

func (l Layout) setAside(path string, copied bool, what string) error {
	kept, err := atomicfile.SetAside(path, l.Data(), copied)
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
