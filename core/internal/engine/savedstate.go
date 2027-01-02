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
	"reflect"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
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

func (g *graph) readSaved() error {
	l, read := g.app.Layout, atomicfile.States{}
	for key, raw := range l.savedOfThings() {
		if isEntries(raw) == nil {
			read[key] = raw
		} else if err := g.keepsWhatCantBeRead(key, l.StateOf(key), false); err != nil {
			logf("%v", err)
		}
	}
	return g.changesSaved(func(_ state.Write, is atomicfile.States) error { maps.Copy(is, read); return nil })
}

func (g *graph) keepsWhatCantBeRead(key, path string, stays bool) error {
	was, why := os.ReadFile(path)
	if errors.Is(why, fs.ErrNotExist) {
		return nil
	}
	read := why == nil
	if read {
		why = g.readsAs(key, was)
	}
	if why == nil {
		return nil
	}
	l := g.app.Layout
	return l.setAside(path, read && stays, l.called(path)+" couldn't be read, so it starts afresh: "+why.Error())
}

func isEntries(raw []byte) error { return json.Unmarshal(raw, new(map[string]json.RawMessage)) }

func (g *graph) readsAs(key string, raw []byte) error {
	if err := isEntries(raw); err != nil {
		return err
	}
	o, mine := g.exists.At(key).(savedThing)
	if !mine {
		return nil
	}
	another := newLike(o)
	return another.restore(state.Write{}, atomicfile.States{key: raw}, key)
}

func newLike(o savedThing) savedThing {
	return reflect.New(reflect.TypeOf(o).Elem()).Interface().(savedThing)
}

type savedUntaken struct{ state.Value[atomicfile.States] }

func (u *savedUntaken) all() atomicfile.States {
	if is := u.Load(); is != nil {
		return *is
	}
	return nil
}

type untakenChange func(w state.Write, is atomicfile.States) error

func (change untakenChange) apply(w state.Write, g *graph) error {
	is := atomicfile.States{}
	maps.Copy(is, g.untaken.all())
	if err := change(w, is); err != nil {
		return err
	}
	return g.untaken.Holds(w, is)
}

func (g *graph) changesSaved(change untakenChange) error { return g.writer.apply(change) }

func (g *graph) toSave(key string) ([]byte, error) {
	var is []byte
	var err error
	g.state.Between(func() { is, err = g.saves(key) })
	return is, err
}

func (g *graph) saves(key string) ([]byte, error) {
	var is any
	if raw, held := g.untaken.all()[key]; held {
		is = raw
	}
	if o, mine := g.exists.At(key).(savedThing); mine {
		is = o.saved()
	}
	if is == nil {
		return nil, nil
	}
	return json.MarshalIndent(is, "", "  ")
}

func (g *graph) savedKeys() map[string]bool {
	keys := map[string]bool{}
	for key := range g.untaken.all() {
		keys[key] = true
	}
	for o := range all[savedThing](g) {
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
