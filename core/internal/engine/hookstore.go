package engine

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/files"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type hookStore struct{ place }

var Hooks Store = &hookStore{place{name: automationsDir, dir: Layout.Automations,
	descFiles: append(slices.Clone(automations.ProgramFiles), "hook.prompt")}}

func (s *hookStore) read(a *App, name string) (Installation, error) {
	dir := a.Layout.Automations()
	h, err := files.Parsed(a.files, dir, name, func() (automations.Definition, error) { return automations.Read(a.files, dir, name) })
	if err != nil {
		return nil, err
	}
	return &automationInstallation{h}, nil
}

func (s *hookStore) load(a *App) ([]Installation, []installation.Broken, error) {
	dir := a.Layout.Automations()
	names, err := automations.Names(a.files, dir)
	var all []Installation
	var broken []installation.Broken
	for _, name := range names {
		x, err := s.read(a, name)
		if err != nil {
			broken = append(broken, installation.Broken{Name: name, Path: automations.Path(a.files, dir, name), Err: err})
			continue
		}
		all = append(all, x)
	}
	return all, broken, err
}

func (a *App) stored(name string) (automations.Stored, string, bool) {
	dir := a.Layout.Automations()
	if !automations.Exists(a.files, dir, name) {
		return automations.Stored{}, "", false
	}
	path := automations.Path(a.files, dir, name)
	if x, err := Hooks.read(a, name); err == nil {
		return x.(*automationInstallation).Stored, path, true
	}
	return automations.Scheduled, path, true
}

func (s *hookStore) Exists(a *App, name string) bool {
	return automations.Exists(a.files, a.Layout.Automations(), name)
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

func (s *hookStore) define(ctx context.Context, a *App, x Installation, staged string, replace bool) (Defined, error) {
	path, warning, err := a.writeHook(ctx, x.(*automationInstallation).Definition, staged, replace)
	return Defined{Path: path, Warning: warning}, err
}

func (s *hookStore) parse(name, from string, raw []byte) (Installation, error) {
	d, err := automations.Parse(name, from, string(raw))
	if err == nil {
		err = automations.RequireOutcome(d)
	}
	return &automationInstallation{d}, err
}

func (s *hookStore) file(a *App, name string) string {
	return automations.Path(a.files, a.Layout.Automations(), name)
}

func (s *hookStore) stage(a *App, x Installation) (string, error) {
	return automations.Stage(a.Layout.Automations(), x.(*automationInstallation).Definition)
}

func (s *hookStore) write(a *App, x Installation, staged string) (string, []string, error) {
	dir, name := a.Layout.Automations(), x.Name()
	err := automations.Write(dir, x.(*automationInstallation).Definition, staged)
	return automations.Path(automations.OnDisk, dir, name), []string{automations.PromptPath(dir, name), filepath.Join(automations.Programs(dir), name)}, err
}

func (s *hookStore) remove(a *App, name string) (string, []string, error) {
	dir := a.Layout.Automations()
	return automations.Path(a.files, dir, name), []string{automations.PromptPath(dir, name), filepath.Join(automations.Programs(dir), name)}, automations.Delete(dir, name)
}

func (s *hookStore) node(g *graph, name string) UserDefined {
	if n, ok := known(g, &automation{Installed: Installed{store: Hooks, name: name}}); ok {
		return n
	}
	return g.newAutomation(name)
}

func (s *hookStore) forget(g *graph, name string) (effect, error) {
	did, err := (&secretsDropped{Keys: []string{pingKey(name)}}).apply(g)
	return did, errors.Join(err, g.app.Memories().Forget(name))
}

func (s *hookStore) deleted(a *App, name string) said.Text {
	st, path, _ := a.stored(name)
	switch d, err := a.readAutomation(name); {
	case err == nil && d.On != nil:
		return said.T("Deleted the ", said.NounOf(st.Section), " "+name+" and its settings.")
	case filepath.Ext(path) == prompts.Ext:
		return said.T("Deleted " + name + " (" + path + ") and its settings.")
	}
	return said.T("Deleted the program " + name + " and its settings (its data folder " + a.Layout.in(st.Data, name) + " is kept).")
}

func (s *hookStore) installed(a *App, id, name, path string) said.Text {
	return said.F("Installed %s as the %s %q (%s), paused and not trusted.\nTurn it on (trust it, and what it depends on): %s",
		id, said.NounOf(s.section(a, name)), name, path, said.Cmd(Hooks.Name(), "trust", name, "--resume"))
}

func (s *hookStore) installFix(name string) said.Text {
	return said.T(said.CmdFrom(Hooks.Name(), "program", "create", name))
}

func (a *App) AddedText(name, path string) said.Text {
	turnOn := said.Cmd(Hooks.Name(), "trust", name, "--resume")
	d, err := a.readAutomation(name)
	switch {
	case err != nil:
		return said.F("Added %s (%s), paused and not trusted.", name, path)
	case d.On != nil:
		return said.F("Added the %s %s (%s), off and not trusted. It runs when %s.\nTurn it on (trust it, and listen): %s",
			said.NounOf(d.Stored.Section), name, path, a.LabeledOn(*d.On).String(), turnOn)
	case d.Program != nil:
		return said.F("Added the program %s (%s), paused and not trusted: it runs only once you trust it, dry runs too.\n"+
			"Turn it on (trust it and run it on its schedule): %s", name, d.Program.Executable, turnOn)
	}
	return said.F("Added %s (%s), paused and not trusted.\nTry it: %s\nTurn it on (trust it, and what it depends on): %s",
		name, path, said.Cmd("run", name, "--dry-run"), turnOn)
}

func (s *hookStore) Read(t *templates.Template, path, text string) error {
	r, err := automations.Parse(t.Name, path, text)
	if err != nil {
		return err
	}
	if err := automations.RequireOutcome(r); err != nil {
		return err
	}
	t.Form, t.Kind = s, templateKind(r)
	t.Describe(r.Description())
	t.Model = r.Prompt != nil
	if r.On != nil {
		t.On = r.On.Type
		if _, ok := builtIn(r.On.Stream); !ok {
			t.Brings(Streams.Noun(), r.On.Stream)
		}
	}
	if r.Program != nil {
		t.Executables = []string{programs.Beside(path, r.Program.Executable)}
		t.Brings(Apps.Noun(), templates.AppNames(*r.Program)...)
	}
	return nil
}

func (s *hookStore) missing(a *App, name string, have []string) error {
	for _, other := range stores {
		if other != s && other.Exists(a, name) {
			return said.Errorf("%s is a %s, not an %s (`%s`)", name, said.NounOf(other.Name()), said.NounOf(""), said.Cmd(other.Name(), "show", name))
		}
	}
	if len(have) == 0 {
		return said.Errorf("no %s %q: there are none installed", said.NounOf(""), name)
	}
	return said.Errorf("no %s %q (have: %s)", said.NounOf(""), name, strings.Join(have, ", "))
}
