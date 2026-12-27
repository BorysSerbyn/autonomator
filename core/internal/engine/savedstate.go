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
)

func (l Layout) savedOfThings() map[string][]byte {
	out := map[string][]byte{}
	for _, key := range l.savedKeys() {
		if raw, err := os.ReadFile(l.StateOf(key)); !errors.Is(err, fs.ErrNotExist) {
			out[key] = raw
		}
	}
	return out
}

func (l Layout) savedKeys() []string {
	var out []string
	for _, d := range stateFolders {
		files, _ := os.ReadDir(filepath.Join(l.State(), d.folder))
		for _, f := range files {
			name, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || strings.HasPrefix(name, ".") {
				continue
			}
			out = append(out, d.key+name)
		}
	}
	return out
}

func (g *graph) readSaved() {
	l := g.app.Layout
	g.mu.Lock()
	defer g.mu.Unlock()
	g.things = atomicfile.States{}
	for key, raw := range l.savedOfThings() {
		if path := l.StateOf(key); json.Unmarshal(raw, new(map[string]json.RawMessage)) != nil {
			g.setAside(path, false, l.startsAfresh(path))
			continue
		}
		g.things[key] = raw
	}
}

func (g *graph) setAside(path string, copied bool, what string) {
	if err := g.app.Layout.setAside(path, copied, what); err != nil {
		g.refused[path] = err
	}
}

func (g *graph) toSave(key string) ([]byte, error) {
	g.writer.mu.Lock()
	defer g.writer.mu.Unlock()
	return g.saves(key)
}

func (g *graph) saves(key string) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	path := g.app.Layout.StateOf(key)
	if why := g.unreadable[path]; why != nil && g.refused[path] == nil {
		g.setAside(path, true, strings.Join(why, "; ")+", so it starts afresh")
	}
	delete(g.unreadable, path)
	var is any
	if raw, held := g.things[key]; held {
		is = raw
	}
	if o, mine := g.exists.At(key).(savedThing); mine {
		is = o.saved()
	}
	if why := g.refused[path]; why != nil || is == nil {
		return nil, why
	}
	return json.MarshalIndent(is, "", "  ")
}

func (g *graph) savedKeys() map[string]bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	keys := map[string]bool{}
	for key := range g.things {
		keys[key] = true
	}
	for _, o := range all[savedThing](g) {
		keys[o.Key()] = true
	}
	return keys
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

func (g *graph) savedNames() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Collect(maps.Keys(g.things))
}

func (g *graph) letGoOfSaved() {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.DeleteFunc(g.things, func(key string, _ json.RawMessage) bool {
		_, taken := g.exists.At(key).(savedThing)
		return taken
	})
}
