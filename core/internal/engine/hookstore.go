package engine

import (
	"context"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type hookStore struct {
	place
	storeWords
}

var (
	Clocked = newHookStore(clockWords)
	Hooks   = newHookStore(hookWords)
)

func newHookStore(w storeWords) *hookStore {
	return &hookStore{place: place{name: w.storeName, noun: w.storeNoun, tree: runnablesTree, descFiles: w.descFiles, dir: Layout.Automations}, storeWords: w}
}

func (s *hookStore) Files(l Layout) HookFolder { return s.files(l) }

func (s *hookStore) DescriptionFiles() []string {
	return append([]string{hookFiles.ProgramFile}, s.place.descFiles...)
}

func (s *hookStore) Exists(l Layout, name string) bool { return s.Files(l).Exists(name) }

func (s *hookStore) hash(l Layout, name string) (string, error) {
	if path := s.Files(l).Path(name); filepath.Ext(path) == prompts.Ext {
		return templates.FileHash(path)
	}
	return dirHash(filepath.Join(s.Files(l).Programs(), name))
}

func (s *hookStore) load(l Layout) ([]Installation, []Broken, error) {
	partials, err := hookFiles.Partials(l.Automations())
	if err != nil {
		return nil, nil, err
	}
	set, err := s.Files(l).Load()
	return folderLoad(set, err, func(r hooks.Hook) Installation { return hookOf(r, s, partials) })
}

func (s *hookStore) add(a *App, name, from string, replace bool) (string, error) {
	r, _, err := a.Add(context.Background(), name, from, replace)
	return r.Path, err
}

func (s *hookStore) remove(l Layout, name string) (string, error) { return s.Files(l).Delete(name) }

func (s *hookStore) data(l Layout, name string) string { return l.in(s.dataDir, name) }

func (s *hookStore) secretPrefix() string { return s.secret }

func (s *hookStore) forget(a *App, name string) error { return a.Memories().Forget(name) }

func (s *hookStore) deleted(l Layout, name, path string) said.Text {
	return s.deletedText(name, path, s.data(l, name))
}

func (s *hookStore) installed(id, name, path string) said.Text {
	return said.So("installed", s.name, id, name, path)
}

func (s *hookStore) installFix(name string) said.Text { return said.So("cmd-create", name) }

func (a *App) AddedText(x *Hook, path string) said.Text {
	name := x.Name()
	switch {
	case x.On() != nil:
		return said.So("added-on-events", x.store.name, name, path, a.LabeledOn(*x.On()).String())
	case x.Program() != nil:
		return said.So("added-program", name, x.Program().Executable)
	}
	return said.So("added-prompt", name, path)
}

func (s *hookStore) Read(t *templates.Template, path, text string) error {
	r, err := hookFiles.Parse(t.Name, path, text)
	if err != nil {
		return err
	}
	if err := hooks.RequireOutcome(r); err != nil {
		return err
	}
	t.Form, t.Kind = storeFor(r), templateKind(r)
	t.Describe(r.Description)
	t.Model = r.Prompt != nil
	if r.On != nil {
		t.On = r.On.Type
		t.Brings(Streams.Noun(), r.On.Stream)
	}
	if r.Program != nil {
		t.Executables = []string{programs.ExecutableBeside(path, text)}
		t.Brings(Apps.Noun(), templates.AppNames(*r.Program)...)
	}
	return nil
}

func (s *hookStore) missing(a *App, name string, _ []string) error {
	for _, other := range stores {
		if !sameTree(s, other) && other.Exists(a.Layout, name) {
			return said.Err("is-not-an-automation", name, other.Name())
		}
	}
	all, _, _ := a.Runnables()
	var have []string
	for _, x := range all {
		have = append(have, x.Name())
	}
	return said.Err("no-automation", append([]string{name}, have...)...)
}

func storeFor(h hooks.Hook) *hookStore {
	if h.On != nil {
		return Hooks
	}
	return Clocked
}

func storeNamed(l Layout, name string) *hookStore {
	if Hooks.Exists(l, name) {
		return Hooks
	}
	return Clocked
}
