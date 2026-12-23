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
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

func (l Layout) savedOfThings() map[string][]byte {
	out := map[string][]byte{}
	for _, d := range stateFolders {
		files, _ := os.ReadDir(filepath.Join(l.State(), d.folder))
		for _, f := range files {
			name, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || strings.HasPrefix(name, ".") {
				continue
			}
			key := d.key + name
			if raw, err := os.ReadFile(l.StateOf(key)); !errors.Is(err, fs.ErrNotExist) {
				out[key] = raw
			}
		}
	}
	return out
}

func (g *graph) readSaved(a *App) *graph {
	l := a.Layout
	g.mu.Lock()
	defer g.mu.Unlock()
	g.app, g.kept, g.installed, g.things = a, map[string]statustree.Node{}, map[string]bool{}, atomicfile.States{}
	g.refused, g.unreadable = map[string]error{}, map[string][]string{}
	for key, raw := range l.savedOfThings() {
		if path := l.StateOf(key); json.Unmarshal(raw, new(map[string]json.RawMessage)) != nil {
			g.setAside(path, false, l.startsAfresh(path))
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

func (g *graph) toSave() (files map[string][]byte, refused map[string]error, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	l := g.app.Layout
	for path, why := range g.unreadable {
		if g.refused[path] == nil {
			g.setAside(path, true, strings.Join(why, "; ")+", so it starts afresh")
		}
	}
	clear(g.unreadable)
	things := map[string]any{}
	for key, raw := range g.things {
		things[key] = raw
	}
	for key, n := range g.kept {
		if o, mine := n.(savedThing); mine {
			delete(things, key)
			if v := o.saved(); v != nil {
				things[key] = v
			}
		}
	}
	files = map[string][]byte{}
	for key, v := range things {
		raw, unwritable := json.MarshalIndent(v, "", "  ")
		files[l.StateOf(key)], err = raw, errors.Join(err, unwritable)
	}
	return files, maps.Clone(g.refused), err
}

func (l Layout) startsAfresh(path string) string {
	return l.called(path) + " couldn't be read, so it starts afresh"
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
