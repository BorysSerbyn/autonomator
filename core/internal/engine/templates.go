package engine

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

var templateForms []templates.Form

func listTemplates(dir string) ([]templates.Template, error) {
	list, _, err := templates.List(dir, promptStore, templateForms...)
	return list, err
}

func TemplateProblems() []error {
	dir, err := product.Templates()
	if err != nil {
		return nil
	}
	_, skipped, _ := templates.List(dir, promptStore, templateForms...)
	return skipped
}

func CheckTemplates(dir string) error { return templates.Check(dir, promptStore, templateForms) }

func formStore(t templates.Template) Store { return t.Form.(Store) }

type promptParser interface {
	parse(name, from string, raw []byte) (Installation, error)
}

func promptOf(t templates.Template, name string, raw []byte) (Installation, error) {
	return t.Form.(promptParser).parse(name, name+prompts.Ext, raw)
}

type TemplateFacts struct {
	templates.Template
	RunsHere         bool            `json:"runsHere"`
	SupportsBackend  bool            `json:"supportsBackend"`
	Installed        bool            `json:"installed"`
	InstalledVersion string          `json:"installedVersion,omitempty"`
	With             []TemplateFacts `json:"with,omitempty"`
}

func (t TemplateFacts) Installable() bool { return t.RunsHere && t.SupportsBackend && !t.Installed }

type templatesListed struct{ All bool }

func (c *Client) Templates(ctx context.Context, all bool) ([]TemplateFacts, error) {
	return requested[[]TemplateFacts](ctx, c, &templatesListed{all}, io.Discard)
}

func (q *templatesListed) answer(_ context.Context, g *graph) (any, error) {
	return g.app.templates(q.All)
}

func (a *App) templates(all bool) ([]TemplateFacts, error) {
	dir, err := product.Templates()
	if err != nil {
		return nil, err
	}
	list, err := listTemplates(dir)
	if err != nil {
		return nil, err
	}
	backend, err := a.Backend()
	if err != nil {
		return nil, err
	}
	records := a.installRecords(list)
	info := func(t templates.Template) TemplateFacts {
		row := TemplateFacts{Template: t, RunsHere: t.RunsHere(), SupportsBackend: t.Supports(backend.Name()), Installed: a.hasInstalled(t.Form, t.Name)}
		if rec, ok := records[formStore(t).key(t.Name)]; ok && row.Installed && rec.Template == t.ID {
			row.InstalledVersion = rec.Version
		}
		return row
	}
	byID, broughtAlong := map[string]templates.Template{}, map[string]bool{}
	for _, t := range list {
		byID[t.ID] = t
	}
	for _, t := range list {
		for _, id := range t.With {
			broughtAlong[id] = broughtAlong[id] || !byID[id].Form.ListedAlone()
		}
	}
	rows := []TemplateFacts{}
	for _, t := range list {
		if broughtAlong[t.ID] || backend.Name() == llm.NoBackend && !t.Supports(backend.Name()) {
			continue
		}
		row := info(t)
		for _, id := range t.With {
			w := byID[id]
			wi := info(w)
			row.RunsHere = row.RunsHere && (wi.Installed || wi.RunsHere)
			row.SupportsBackend = row.SupportsBackend && (wi.Installed || wi.SupportsBackend)
			if !wi.Installed {
				row.Params = templateParams(row.Params, w)
			}
			row.With = append(row.With, wi)
		}
		if !all && !row.RunsHere {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func templateParams(params []prompts.Param, with ...templates.Template) []prompts.Param {
	out := slices.Clone(params)
	for _, w := range with {
		for _, p := range w.Params {
			if !slices.ContainsFunc(out, func(q prompts.Param) bool { return q.Name == p.Name }) {
				out = append(out, p)
			}
		}
	}
	return out
}

type TemplatePlan struct {
	Name     string
	Template templates.Template
	With     []templates.Template
	Kept     []KeptInstalled
	Params   []prompts.Param
}

type KeptInstalled struct {
	Kind    string `json:"kind" jsonschema:"enum=automation,enum=stream,enum=app,enum=plugin,enum=dataset"`
	Name    string `json:"name"`
	Another bool   `json:"another,omitempty" desc:"Another is true when it isn't the one this template brings, but one of my\nown or another template's, which may not be what the others need."`
	id      string
}

type templatePlanned struct{ ID, As string }

func (c *Client) PlanTemplate(ctx context.Context, id, as string) (TemplatePlan, error) {
	return requested[TemplatePlan](ctx, c, &templatePlanned{id, as}, io.Discard)
}

func (q *templatePlanned) answer(_ context.Context, g *graph) (any, error) {
	return g.app.planTemplate(q.ID, q.As)
}

func (a *App) planTemplate(id, as string) (TemplatePlan, error) {
	dir, err := product.Templates()
	if err != nil {
		return TemplatePlan{}, err
	}
	t, err := templates.Find(dir, id, promptStore, templateForms...)
	if err != nil {
		return TemplatePlan{}, err
	}
	plan := TemplatePlan{Name: cmp.Or(as, t.Name), Template: t}
	if !names.Valid(plan.Name) {
		return TemplatePlan{}, fmt.Errorf("%q can't be the name of the %s: lowercase letters, digits and dashes", plan.Name, t.Kind)
	}
	all, err := listTemplates(dir)
	if err != nil {
		return TemplatePlan{}, err
	}
	records := a.installRecords(all)
	with, err := t.Brought(all, func(form templates.Form, name string) bool {
		if !a.hasInstalled(form, name) {
			return false
		}
		of := records[form.(Store).key(name)].Template
		kept := KeptInstalled{Kind: form.Noun(), Name: name, id: form.(Store).key(name), Another: slices.ContainsFunc(all, func(o templates.Template) bool { return o.Form == form && o.Name == name && o.ID != of })}
		if !slices.Contains(plan.Kept, kept) {
			plan.Kept = append(plan.Kept, kept)
		}
		return true
	})
	if err != nil {
		return TemplatePlan{}, err
	}
	for _, w := range with {
		if err := a.canInstall(w); err != nil {
			return TemplatePlan{}, fmt.Errorf("%s needs the %s %s: %w", t.ID, w.Kind, w.Name, err)
		}
		if why := a.graph.nameTaken(formStore(w), w.Name); !why.IsZero() {
			return TemplatePlan{}, said.Errorf("%s needs the %s %s, and %s", t.ID, w.Kind, w.Name, why)
		}
		plan.With = append(plan.With, w)
	}
	if err := a.canInstall(t); err != nil {
		return TemplatePlan{}, err
	}
	if why := a.graph.nameTaken(formStore(t), plan.Name); !why.IsZero() {
		return TemplatePlan{}, &said.Error{Text: why}
	}
	plan.Params = templateParams(t.Params, plan.With...)
	return plan, nil
}

func (a *App) hasInstalled(form templates.Form, name string) bool {
	return a.graph.at(form.(Store), name) != nil
}

func (a *App) canInstall(t templates.Template) error {
	if !t.RunsHere() {
		return fmt.Errorf("%s runs on %s, not %s", t.ID, strings.Join(t.Platforms, ", "), prompts.Platform())
	}
	backend, err := a.Backend()
	if err != nil {
		return err
	}
	if p := a.NoModel(); p != nil && t.Model {
		return fmt.Errorf("%s runs on a model, and %w", t.ID, p.Err())
	}
	if !t.Supports(backend.Name()) {
		return said.Errorf("%s works only with the %s backend, and llm.backend is %s: switch with `%s` first", t.ID, strings.Join(t.Backends, " or "), backend.Name(), said.Cmd("settings", "set", "llm.backend", t.Backends[0]))
	}
	return nil
}

type Added struct {
	Kind string    `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=stream,enum=app,enum=plugin,enum=dataset" desc:"Kind is what installing it adds."`
	Name string    `json:"name"`
	Path string    `json:"path" desc:"Path is its file in the app's folders."`
	Off  bool      `json:"off,omitempty" desc:"Off is true when trusting what needs it leaves it off (an automation):\nit's turned on by itself."`
	Text said.Text `json:"-"`
}

type TemplateInstalled struct {
	Added    []addedText     `json:"added"`
	Kept     []KeptInstalled `json:"kept,omitempty"`
	Warnings []string        `json:"warnings,omitempty"`
}

type addedText struct {
	Added
	Text said.Text `json:"text"`
}

type templateInstallAct struct {
	ID, As string
	Values map[string]string
}

func (c *Client) InstallTemplate(ctx context.Context, plan TemplatePlan, values map[string]string, log io.Writer) (added []Added, done TemplateInstalled, err error) {
	done, err = requested[TemplateInstalled](ctx, c, &templateInstallAct{ID: plan.Template.ID, As: plan.Name, Values: values}, log)
	for _, x := range done.Added {
		x.Added.Text = x.Text
		added = append(added, x.Added)
	}
	return added, done, err
}

func (a *App) installTemplateNamed(ctx context.Context, x templateInstallAct, log io.Writer) (TemplateInstalled, error) {
	plan, err := a.planTemplate(x.ID, x.As)
	if err != nil {
		return TemplateInstalled{}, err
	}
	return a.installTemplate(ctx, plan, x.Values, log)
}

func (a *App) installTemplate(ctx context.Context, plan TemplatePlan, values map[string]string, log io.Writer) (TemplateInstalled, error) {
	done := TemplateInstalled{Kept: plan.Kept, Warnings: a.setOtherwise(plan.Kept, values)}
	var all []fromTemplate
	for _, w := range plan.With {
		all = append(all, fromTemplate{Template: w, as: w.Name, values: values})
	}
	all = append(all, fromTemplate{Template: plan.Template, as: plan.Name, values: values})
	if _, err := a.takeFromTemplates(ctx, all, log); err != nil {
		return TemplateInstalled{}, err
	}
	for i, t := range all {
		s := formStore(t.Template)
		x, err := a.find(s, t.as)
		if err != nil {
			return TemplateInstalled{}, err
		}
		o, pauses := a.graph.at(s, t.as).(pausable)
		text := s.installed(a, t.ID, x)
		if i < len(plan.With) {
			text = said.T("Installed the " + t.Kind + " " + t.as + " (" + x.Path() + "), which it needs, not trusted.")
		}
		done.Added = append(done.Added, addedText{Added{Kind: t.Kind, Name: t.as, Path: x.Path(), Off: pauses && o.pausing().Load() != nil}, text})
	}
	return done, nil
}

func (a *App) setOtherwise(kept []KeptInstalled, values map[string]string) (warnings []string) {
	for _, k := range kept {
		o, err := a.graph.installedAs(k.id)
		if err != nil || o.installed().template.Load() == nil {
			continue
		}
		rec := o.installed().template.Load()
		for _, param := range slices.Sorted(maps.Keys(rec.Values)) {
			if v, given := values[param]; given && v != rec.Values[param] {
				warnings = append(warnings, fmt.Sprintf("the %s %s was installed with the %s %s and stays so, while what's installed now, which uses it, has %s", k.Kind, k.Name, param, rec.Values[param], v))
			}
		}
	}
	return warnings
}
