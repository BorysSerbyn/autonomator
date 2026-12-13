package engine

import (
	"context"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"
)

type hookStore struct{ place }

var Hooks Store = &hookStore{place{name: "automations", noun: "automation", dir: Layout.Automations,
	descFiles: []string{"automation.yaml", "routine.yaml", "program.yaml", "hook.yaml", "hook.prompt"}}}

func (s *hookStore) load(l Layout) ([]Installation, []Broken, error) {
	f, err := read.Hooks(l.Automations())
	if err != nil {
		return nil, nil, err
	}
	var out []Installation
	for _, h := range f.Hooks {
		out = append(out, hookOf(h, f.Partials))
	}
	var broken []Broken
	for _, b := range f.Broken {
		broken = append(broken, Broken{Name: b.Name, Path: b.Path, Err: b.Err, stored: b.Stored})
	}
	return out, broken, nil
}

func (a *App) stored(name string) (hooks.Stored, string, bool) {
	all, broken, _ := a.installed(Hooks)
	for _, x := range all {
		if x.Name() == name {
			return x.(*Hook).r.Stored, x.Path(), true
		}
	}
	for _, b := range broken {
		if b.Name == name {
			return b.stored, b.Path, true
		}
	}
	return hooks.Stored{}, "", false
}

func (s *hookStore) Exists(a *App, name string) bool {
	_, _, ok := a.stored(name)
	return ok
}

func (s *hookStore) section(a *App, name string) string {
	st, _, _ := a.stored(name)
	return st.Section
}

func (s *hookStore) hash(a *App, name string) (string, error) {
	_, path, _ := a.stored(name)
	if filepath.Ext(path) == prompts.Ext {
		return templates.FileHash(path)
	}
	return dirHash(filepath.Dir(path))
}

func (s *hookStore) writer(w userfiles.Writers) userfiles.Writer { return w.Hooks }

func (s *hookStore) add(a *App, w userfiles.Writers, name, from string, replace bool) (string, error) {
	path, _, err := a.Add(context.Background(), w, name, from, replace)
	return path, err
}

func (s *hookStore) forget(a *App, name string) error { return a.Memories().Forget(name) }

func (s *hookStore) deleted(a *App, name string) said.Text {
	st, path, _ := a.stored(name)
	switch x, err := a.Runnable(name); {
	case err == nil && x.On() != nil:
		return said.So("deleted", st.Section, name)
	case filepath.Ext(path) == prompts.Ext:
		return said.So("deleted-prompt", name, path)
	}
	return said.So("deleted-program", name, a.Layout.in(st.Data, name))
}

func (s *hookStore) installed(a *App, id, name, path string) said.Text {
	return said.So("installed", s.section(a, name), id, name, path)
}

func (s *hookStore) installFix(name string) said.Text { return said.So("cmd-create", name) }

func (a *App) AddedText(x *Hook, path string) said.Text {
	name := x.Name()
	switch {
	case x.On() != nil:
		return said.So("added-on-events", x.Section(), name, path, a.LabeledOn(*x.On()).String())
	case x.Program() != nil:
		return said.So("added-program", name, x.Program().Executable)
	}
	return said.So("added-prompt", name, path)
}

func (s *hookStore) Read(t *templates.Template, path, text string) error {
	r, err := read.Hook(t.Name, path, text)
	if err != nil {
		return err
	}
	if err := hooks.RequireOutcome(r); err != nil {
		return err
	}
	t.Form, t.Kind = s, templateKind(r)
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
		if other != s && other.Exists(a, name) {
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
