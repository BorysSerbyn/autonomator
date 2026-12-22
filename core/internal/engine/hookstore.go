package engine

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type hookStore struct{ place }

var Hooks Store = &hookStore{place{name: automationsDir, dir: Layout.Automations,
	descFiles: append(slices.Clone(automations.ProgramFiles), "hook.prompt")}}

func (s *hookStore) key(name string) string { return automationKey + name }

func (s *hookStore) section() string { return automations.Scheduled.Section }

func (s *hookStore) named(rel string) (name string, all bool) {
	kind, file, _ := strings.Cut(rel, string(filepath.Separator))
	file, _, _ = strings.Cut(file, string(filepath.Separator))
	switch kind {
	case filepath.Base(automations.Programs("")):
	case filepath.Base(automations.Prompts("")):
		stem, prompt := strings.CutSuffix(file, prompts.Ext)
		if file != "" && !prompt {
			return "", false
		}
		if strings.HasPrefix(stem, prompts.PartialPrefix) {
			return "", true
		}
		file = stem
	default:
		return "", rel == "."
	}
	if strings.HasPrefix(file, ".") {
		return "", false
	}
	return file, file == ""
}

func (s *hookStore) names(l Layout) ([]string, error) { return automations.Names(l.Automations()) }

func (s *hookStore) read(l Layout, name string) (Installation, error) {
	d, err := automations.ReadIn(l.Automations(), name)
	return withPartials(l, d, err)
}

func (s *hookStore) placed(l Layout, x Installation, staged string) (Installation, error) {
	d, err := automations.Placed(l.Automations(), x.(*automationDefinition).Definition, staged)
	return withPartials(l, d, err)
}

func withPartials(l Layout, d automations.Definition, err error) (Installation, error) {
	if err != nil {
		return nil, err
	}
	def := &automationDefinition{Definition: d}
	if d.Prompt != nil {
		def.Partials = automations.Partials(l.Automations(), d.Source())
	}
	return def, nil
}

func (s *hookStore) file(l Layout, name string) string {
	return automations.Path(l.Automations(), name)
}

func (s *hookStore) onDisk(l Layout, name string) (string, error) {
	return automations.OnDisk(l.Automations(), name)
}

func (s *hookStore) define(ctx context.Context, a *App, x Installation, staged string, replace bool) (Defined, error) {
	d := x.(*automationDefinition).Definition
	warning, err := a.writeHook(ctx, d, staged, replace)
	done := Defined{Warning: warning}
	if err != nil {
		return done, err
	}
	done.Path = s.file(a.Layout, d.Name())
	if replace {
		done.LeftBehind = a.leftBehind(d)
	} else {
		done.Text = a.addedText(d, done.Path)
	}
	return done, nil
}

func (s *hookStore) parse(name, from string, raw []byte) (Installation, error) {
	d, err := automations.Parse(name, from, string(raw))
	if err == nil {
		err = automations.RequireOutcome(d)
	}
	return &automationDefinition{Definition: d}, err
}

func (s *hookStore) stage(l Layout, x Installation) (string, error) {
	return automations.Stage(l.Automations(), x.(*automationDefinition).Definition)
}

func (s *hookStore) write(l Layout, x Installation, staged string) error {
	return automations.Write(l.Automations(), x.(*automationDefinition).Definition, staged)
}

func (s *hookStore) remove(l Layout, name string) error {
	return automations.Delete(l.Automations(), name)
}

func (s *hookStore) node(g *graph, name string) UserDefined {
	return g.newAutomation(name)
}

func (s *hookStore) forget(g *graph, name string) (effect, error) {
	did, err := (&secretsDropped{Keys: []string{pingKey(name)}}).apply(g)
	return did, errors.Join(err, g.app.Memories().Forget(name))
}

func (s *hookStore) deleted(a *App, o UserDefined) said.Text {
	name, path := o.Name(), s.file(a.Layout, o.Name())
	d, _ := o.defined().(*automationDefinition)
	switch {
	case d != nil && d.On != nil:
		return said.T("Deleted the ", said.NounOf(d.Section()), " "+name+" and its settings.")
	case filepath.Ext(path) == prompts.Ext:
		return said.T("Deleted " + name + " (" + path + ") and its settings.")
	}
	stored := automations.Scheduled
	if d != nil {
		stored = d.Stored
	}
	return said.T("Deleted the program " + name + " and its settings (its data folder " + a.Layout.in(stored.Data, name) + " is kept).")
}

func (s *hookStore) installed(_ *App, id string, x Installation) said.Text {
	return said.F("Installed %s as the %s %q (%s), paused and not trusted.\nTurn it on (trust it, and what it depends on): %s",
		id, said.NounOf(x.Section()), x.Name(), x.Path(), said.Cmd(Hooks.Name(), "trust", x.Name(), "--resume"))
}

func (s *hookStore) installFix(name string) said.Text {
	return said.T(said.CmdFrom(Hooks.Name(), "program", "create", name))
}

func (a *App) addedText(d automations.Definition, path string) said.Text {
	name := d.Name()
	turnOn := said.Cmd(Hooks.Name(), "trust", name, "--resume")
	switch {
	case d.On != nil:
		return said.F("Added the %s %s (%s), off and not trusted. It runs when %s.\nTurn it on (trust it, and listen): %s",
			said.NounOf(d.Stored.Section), name, path, a.LabeledOn(*d.On).String(), turnOn)
	case d.Program != nil:
		return said.F("Added the program %s (%s), paused and not trusted: it runs only once you trust it, dry runs too.\n"+
			"Turn it on (trust it and run it on its schedule): %s", name, filepath.Join(filepath.Dir(path), filepath.Base(d.Program.Executable)), turnOn)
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
		if other != s && a.graph.at(other, name) != nil {
			return said.Errorf("%s is a %s, not an %s (`%s`)", name, said.NounOf(other.Name()), said.NounOf(""), said.Cmd(other.Name(), "show", name))
		}
	}
	if len(have) == 0 {
		return said.Errorf("no %s %q: there are none installed", said.NounOf(""), name)
	}
	return said.Errorf("no %s %q (have: %s)", said.NounOf(""), name, strings.Join(have, ", "))
}
