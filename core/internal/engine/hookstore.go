package engine

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type hookStore struct{ place }

var Hooks Store = &hookStore{place{name: automationsDir, noun: "automation", dir: Layout.Automations, required: true, shared: true, listedAlone: true, beforeRecords: true,
	descFiles: append(slices.Clone(automations.ProgramFiles), "hook.prompt")}}

func (s *hookStore) key(name string) string { return automationKey + name }

func (s *hookStore) section() string { return automations.Scheduled }

func (s *hookStore) secretPrefix() string { return "program" }

func (s *hookStore) names(l Layout) ([]string, error) { return automations.Names(l.Automations()) }

func (s *hookStore) read(l Layout, name string) (Definition, error) {
	d, err := automations.ReadIn(l.Automations(), name)
	return withPartials(l, d, err)
}

func (x *automationDefinition) placed(l Layout, staged string) (Installation, error) {
	d, err := automations.Placed(l.Automations(), x.Definition, staged)
	return withPartials(l, d, err)
}

func (x *automationDefinition) coming(a *App) coming {
	n := a.graph.automation(x.Name())
	if n == nil {
		n = newAutomation(x.Name())
	}
	def := n.settled(a, x)
	c := coming{Installation: def, needs: slices.Concat(actionDependencies(def.Definition), whatItReliesOn(def.Definition), triggerDependencies(a, def.Definition))}
	if def.Prompt != nil && a.graph.firstUsable(def.providers()) == nil {
		none := *withoutAProvider(def)
		none.What = said.T(def.Name()+": ", none.What)
		c.lacks = []problem.Problem{none}
	}
	c.says = func(ctx context.Context, is *statustree.Status, needs []dependsOn) DependencyFacts {
		shown := automationShown{name: def.Name(), section: def.Section(), set: automationSet{def: def}}
		v := shown.readiness(is).view(needs, evaluating.Now(a.graph.theApp().listable))
		v.Trusted, v.Actions, v.Unmet = false, nil, nil
		a.inspect(ctx, def, v)
		return DependencyFacts{Automation: v}
	}
	return c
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

func (s *hookStore) onDisk(l Layout) func(name string) (string, error) {
	return automations.OnDisk(l.Automations())
}

func (x *automationDefinition) define(ctx context.Context, a *App, how howDefined, _ io.Writer) (Defined, error) {
	d := x.Definition
	warning, err := a.writeHook(ctx, d, how.Staged, how.Replace)
	done := Defined{Warning: warning}
	if err != nil {
		return done, err
	}
	done.Path = Hooks.file(a.Layout, d.Name())
	if !how.Replace {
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

func (x *automationDefinition) stage(l Layout) (string, error) {
	return automations.Stage(l.Automations(), x.Definition)
}

func (x *automationDefinition) write(l Layout, staged string) error {
	return automations.Write(l.Automations(), x.Definition, staged)
}

func (s *hookStore) remove(l Layout, name string) error {
	return automations.Delete(l.Automations(), name)
}

func (s *hookStore) node(name string) definedByFile { return newAutomation(name) }

func (s *hookStore) deleted(a *App, o definedByFile) said.Text {
	name, path := o.Name(), s.file(a.Layout, o.Name())
	d, _ := o.says().(*automationDefinition)
	switch {
	case d != nil && d.Prompt != nil && d.On != nil:
		return said.T("Deleted the ", said.NounOf(d.Section()), " "+name+" and its settings.")
	case filepath.Ext(path) == prompts.Ext:
		return said.T("Deleted " + name + " (" + path + ") and its settings.")
	}
	return said.T("Deleted the program " + name + " and its settings (its data folder " + a.Layout.ProgramData(name) + " is kept).")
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
			said.NounOf(d.Section()), name, path, a.LabeledOn(*d.On).String(), turnOn)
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
			t.Brings(formOf(Streams), r.On.Stream)
		}
	}
	if r.Program != nil {
		t.Executables = []string{programs.Beside(path, r.Program.Executable)}
		bringsWhatItUses(t, *r.Program)
	}
	if r.Prompt != nil {
		t.Brings(formOf(Plugins), r.Prompt.Servers...)
	}
	t.Brings(s, r.ReliesOn...)
	return nil
}

func (s *hookStore) missing(a *App, name string, have []string) error {
	for _, other := range stores {
		if other != s && other.sharesNames() && a.graph.at(other, name) != nil {
			return said.Errorf("%s is a %s, not an %s (`%s`)", name, said.NounOf(other.Name()), said.NounOf(""), said.Cmd(other.Name(), "show", name))
		}
	}
	if len(have) == 0 {
		return said.Errorf("no %s %q: there are none installed", said.NounOf(""), name)
	}
	return said.Errorf("no %s %q (have: %s)", said.NounOf(""), name, strings.Join(have, ", "))
}
