package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"
)

type hookStore struct{ place }

var Hooks Store = &hookStore{place{name: automationsDir, dir: Layout.Automations,
	descFiles: func(r userfiles.Readers) []string { return r.HookFiles }}}

func (s *hookStore) read(a *App, name string) (Installation, error) { return a.find(s, name) }

func (s *hookStore) load(a *App) ([]Installation, []installation.Broken, error) {
	if a.graph != nil {
		all, broken := a.graph.listedHooks()
		return all, broken, nil
	}
	return s.onDisk(a)
}

func (s *hookStore) onDisk(a *App) ([]Installation, []installation.Broken, error) {
	f, err := read.Hooks(a.Layout.Automations())
	if err != nil {
		return nil, nil, err
	}
	var out []Installation
	for _, h := range f.Hooks {
		out = append(out, automationOf(h, f.Partials))
	}
	return out, f.Broken, nil
}

func (a *App) stored(name string) (hooks.Stored, string, bool) {
	all, broken, _ := a.installed(Hooks)
	for _, x := range all {
		if x.Name() == name {
			return x.(*Automation).Stored, x.Path(), true
		}
	}
	for _, b := range broken {
		if b.Name == name {
			return read.BrokenHooks, b.Path, true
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

func (s *hookStore) node(g *graph, name string) UserDefined { return g.newAutomation(name) }

func (s *hookStore) forget(a *App, name string) error {
	return errors.Join(a.Memories().Forget(name), a.deleteSecrets([]string{pingKey(name)}))
}

func (s *hookStore) deleted(a *App, name string) said.Text {
	st, path, _ := a.stored(name)
	switch x, err := a.Runnable(name); {
	case err == nil && x.On != nil:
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

func (a *App) AddedText(x *Automation, path string) said.Text {
	name := x.Name()
	turnOn := said.Cmd(Hooks.Name(), "trust", name, "--resume")
	switch {
	case x.On != nil:
		return said.F("Added the %s %s (%s), off and not trusted. It runs when %s.\nTurn it on (trust it, and listen): %s",
			said.NounOf(x.Section()), name, path, a.LabeledOn(*x.On).String(), turnOn)
	case x.Program != nil:
		return said.F("Added the program %s (%s), paused and not trusted: it runs only once you trust it, dry runs too.\n"+
			"Turn it on (trust it and run it on its schedule): %s", name, x.Program.Executable, turnOn)
	}
	return said.F("Added %s (%s), paused and not trusted.\nTry it: %s\nTurn it on (trust it, and what it depends on): %s",
		name, path, said.Cmd("run", name, "--dry-run"), turnOn)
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

func (s *hookStore) missing(a *App, name string, _ []string) error {
	for _, other := range stores {
		if other != s && other.Exists(a, name) {
			return said.Errorf("%s is a %s, not an %s (`%s`)", name, said.NounOf(other.Name()), said.NounOf(""), said.Cmd(other.Name(), "show", name))
		}
	}
	all, _, _ := a.Runnables()
	var have []string
	for _, x := range all {
		have = append(have, x.Name())
	}
	if len(have) == 0 {
		return said.Errorf("no %s %q: there are none installed", said.NounOf(""), name)
	}
	return said.Errorf("no %s %q (have: %s)", said.NounOf(""), name, strings.Join(have, ", "))
}

func (g *graph) listedHooks() ([]Installation, []installation.Broken) {
	var all []Installation
	var broken []installation.Broken
	for _, n := range installed[*automation](g) {
		switch l := n.listed.Load(); {
		case l == nil:
		case l.broken != nil:
			broken = append(broken, *l.broken)
		default:
			all = append(all, l.x)
		}
	}
	return all, broken
}
