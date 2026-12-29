package engine

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"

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

func switchTo(kind string) said.Part {
	if kind == settings.ModelAPI {
		return said.Cmd("setup", "--backend")
	}
	return said.Cmd("settings", "set", settings.BackendSetting, kind)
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
	kind := settings.BackendKind(backend.Name())
	records := a.installRecords(list)
	info := func(t templates.Template) TemplateFacts {
		row := TemplateFacts{Template: t, RunsHere: t.RunsHere(), SupportsBackend: t.Supports(kind), Installed: a.graph.at(formStore(t), t.Name) != nil}
		if rec, ok := records[t.Name]; ok && row.Installed && rec.Template == t.ID {
			row.InstalledVersion = rec.Version
		}
		return row
	}
	broughtAlong := map[string]bool{}
	for _, t := range list {
		with, _ := t.Brought(list, templateForms, nil)
		for _, w := range with {
			broughtAlong[w.ID] = broughtAlong[w.ID] || w.Form.Required()
		}
	}
	rows := []TemplateFacts{}
	for _, t := range list {
		if broughtAlong[t.ID] || backend.Name() == llm.NoBackend && !t.Supports(kind) {
			continue
		}
		row := info(t)
		with, _ := t.Brought(list, templateForms, nil)
		for _, w := range with {
			wi := info(w)
			switch {
			case w.Form.Required():
				row.RunsHere = row.RunsHere && (wi.Installed || wi.RunsHere)
			case !wi.RunsHere:
				continue
			}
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
	Params   []prompts.Param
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
	if !t.RunsHere() {
		return TemplatePlan{}, fmt.Errorf("%s runs on %s, not %s", t.ID, strings.Join(t.Platforms, ", "), prompts.Platform())
	}
	backend, err := a.Backend()
	if err != nil {
		return TemplatePlan{}, err
	}
	if p := a.NoModel(); p != nil && t.Model {
		return TemplatePlan{}, fmt.Errorf("%s runs on a model, and %w", t.ID, p.Err())
	}
	if !t.Supports(settings.BackendKind(backend.Name())) {
		return TemplatePlan{}, said.Errorf("%s works only with the %s backend, and llm.backend is %s: switch with `%s` first", t.ID, strings.Join(t.Backends, " or "), cmp.Or(backend.Name(), "not set"), switchTo(t.Backends[0]))
	}
	plan := TemplatePlan{Name: cmp.Or(as, t.Name), Template: t}
	all, err := listTemplates(dir)
	if err != nil {
		return TemplatePlan{}, err
	}
	with, err := a.bringing(all, t)
	if err != nil {
		return TemplatePlan{}, err
	}
	plan.With = with
	plan.Params = templateParams(t.Params, plan.With...)
	if !names.Valid(plan.Name) {
		return TemplatePlan{}, fmt.Errorf("%q can't be the name of the %s: lowercase letters, digits and dashes", plan.Name, t.Kind)
	}
	return plan, nil
}

func (a *App) bringing(all []templates.Template, t templates.Template) ([]templates.Template, error) {
	have := func(kind, name string) bool {
		i := slices.IndexFunc(stores, func(s Store) bool { return s.Noun() == kind })
		return i >= 0 && a.graph.at(stores[i], name) != nil
	}
	with, err := t.Brought(all, templateForms, have)
	if err != nil {
		return nil, fmt.Errorf("%s: %w; add it first", t.ID, err)
	}
	var out []templates.Template
	for _, w := range with {
		switch {
		case slices.ContainsFunc(out, func(o templates.Template) bool { return o.ID == w.ID }):
			continue
		case !w.RunsHere() && w.Form.Required():
			return nil, fmt.Errorf("%s needs the %s %s, which runs on %s, not %s", t.ID, w.Kind, w.ID, strings.Join(w.Platforms, ", "), prompts.Platform())
		case !w.RunsHere():
			continue
		}
		more, err := a.bringing(all, w)
		if err != nil {
			return nil, err
		}
		out = append(append(out, more...), w)
	}
	return out, nil
}

type Added struct {
	Kind string    `json:"kind" jsonschema:"enum=routine,enum=hook,enum=stream,enum=app" desc:"Kind is what installing it adds."`
	Name string    `json:"name"`
	Path string    `json:"path" desc:"Path is its file in the app's folders."`
	Text said.Text `json:"-"`
}

type TemplateInstalled struct {
	Added   []addedText `json:"added"`
	Warning string      `json:"warning,omitempty"`
}

type addedText struct {
	Added
	Text said.Text `json:"text"`
}

type templateInstallAct struct {
	ID, As string
	Values map[string]string
}

func (c *Client) InstallTemplate(ctx context.Context, plan TemplatePlan, values map[string]string, log io.Writer) ([]Added, string, error) {
	done, err := requested[TemplateInstalled](ctx, c, &templateInstallAct{ID: plan.Template.ID, As: plan.Name, Values: values}, log)
	var added []Added
	for _, x := range done.Added {
		x.Added.Text = x.Text
		added = append(added, x.Added)
	}
	return added, done.Warning, err
}

func (a *App) installTemplateNamed(ctx context.Context, x templateInstallAct, log io.Writer) (TemplateInstalled, error) {
	plan, err := a.planTemplate(x.ID, x.As)
	if err != nil {
		return TemplateInstalled{}, err
	}
	added, warning, err := a.installTemplate(ctx, plan, x.Values, log)
	done := TemplateInstalled{Warning: warning}
	for _, one := range added {
		done.Added = append(done.Added, addedText{one, one.Text})
	}
	return done, err
}

func (a *App) installTemplate(ctx context.Context, plan TemplatePlan, values map[string]string, log io.Writer) (added []Added, warning string, err error) {
	t, name := plan.Template, plan.Name
	if !t.Folder() {
		x, err := a.installPrompt(ctx, t, name, values)
		if err != nil {
			return nil, "", err
		}
		if err := a.RecordInstall(name, t, nil); err != nil {
			warning = fmt.Sprintf("recording %s's install (so template updates can be offered): %v", name, err)
		}
		return []Added{{Kind: t.Kind, Name: name, Path: x.Path(), Text: formStore(t).installed(a, t.ID, x)}}, warning, nil
	}
	for _, with := range plan.With {
		x, err := a.installFolder(ctx, with, with.Name, values, log)
		if err != nil {
			a.uninstall(added)
			return nil, "", fmt.Errorf("installing the %s %s (%s), which %s needs: %w", with.Kind, with.Name, with.ID, t.ID, err)
		}
		added = append(added, Added{Kind: with.Kind, Name: with.Name, Path: x.Path(),
			Text: said.T("Installed the " + with.Kind + " " + with.Name + " (" + x.Path() + "), which it needs, not trusted.")})
	}
	x, err := a.installFolder(ctx, t, name, values, log)
	if err != nil {
		a.uninstall(added)
		return nil, "", err
	}
	for _, with := range plan.With {
		if err := a.RecordInstall(with.Name, with, values); err != nil {
			logf("templates: recording %s's install: %v", with.Name, err)
		}
	}
	if err := a.RecordInstall(name, t, values); err != nil {
		logf("templates: recording %s's install: %v", name, err)
	}
	return append(added, Added{Kind: t.Kind, Name: name, Path: x.Path(), Text: formStore(t).installed(a, t.ID, x)}), "", nil
}

func (a *App) uninstall(added []Added) {
	for _, x := range added {
		if o := a.graph.installedOwner(x.Name); o != nil {
			_, _ = a.deleteHere(context.Background(), deleteAct{Store: o.fromFile().store.Name(), Name: x.Name})
		}
	}
}

func (a *App) installPrompt(ctx context.Context, t templates.Template, name string, values map[string]string) (Installation, error) {
	if err := prompts.RequireOutcome(t.Prompt); err != nil {
		return nil, fmt.Errorf("template %s: %w", t.ID, err)
	}
	src, err := os.ReadFile(t.Path)
	if err != nil {
		return nil, err
	}
	parsed, err := promptOf(t, name, src)
	if err != nil {
		return nil, fmt.Errorf("template %s: %w", t.ID, err)
	}
	chosen := map[string]string{}
	for _, p := range t.Params {
		if v, ok := values[p.Name]; ok {
			if _, err := p.Setting(automations.Key(name, "")).Parse(v); err != nil {
				return nil, err
			}
			chosen["params."+p.Name] = v
		}
	}
	if _, err := a.written(ctx, parsed, "", false); err != nil {
		return nil, err
	}
	if err := a.change(&chosenFor{name, chosen}); err != nil {
		return nil, err
	}
	return a.find(parsed.Store(), name)
}

func (a *App) installFolder(ctx context.Context, t templates.Template, name string, values map[string]string, log io.Writer) (Installation, error) {
	tmp, err := os.MkdirTemp("", "template-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	desc, err := t.Stage(ctx, values, tmp, log)
	if err != nil {
		return nil, err
	}
	if _, err := a.define(ctx, formStore(t), name, desc, false); err != nil {
		return nil, err
	}
	return a.find(formStore(t), name)
}

type chosenFor struct {
	name   string
	values map[string]string
}

func (c *chosenFor) apply(g *graph) error {
	n, err := g.configurable(c.name)
	if err != nil {
		return err
	}
	n.choose(func(chosen map[string]string) { maps.Copy(chosen, c.values) })
	return nil
}
