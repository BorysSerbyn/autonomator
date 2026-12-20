package engine

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"

	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

func folderForms() []templates.Form {
	forms := make([]templates.Form, len(stores))
	for i, s := range stores {
		forms[i] = s
	}
	return forms
}

func listTemplates(dir string) ([]templates.Template, error) {
	list, _, err := templates.List(dir, promptStore, folderForms()...)
	return list, err
}

func TemplateProblems() []error {
	dir, err := product.Templates()
	if err != nil {
		return nil
	}
	_, skipped, _ := templates.List(dir, promptStore, folderForms()...)
	return skipped
}

func CheckTemplates(dir string) error { return templates.Check(dir, promptStore, folderForms()) }

func formStore(t templates.Template) Store { return t.Form.(Store) }

type TemplateFacts struct {
	templates.Template
	RunsHere         bool            `json:"runsHere"`
	SupportsBackend  bool            `json:"supportsBackend"`
	Installed        bool            `json:"installed"`
	InstalledVersion string          `json:"installedVersion,omitempty"`
	With             []TemplateFacts `json:"with,omitempty"`
}

func (t TemplateFacts) Installable() bool { return t.RunsHere && t.SupportsBackend && !t.Installed }

func (a *App) Templates(all bool) ([]TemplateFacts, error) {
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
	records, _, err := a.installRecords(list)
	if err != nil {
		return nil, err
	}
	info := func(t templates.Template) TemplateFacts {
		row := TemplateFacts{Template: t, RunsHere: t.RunsHere(), SupportsBackend: t.Supports(backend.Name()), Installed: formStore(t).Exists(a, t.Name)}
		if rec, ok := records.Installs[t.Name]; ok && row.Installed && rec.Template == t.ID {
			row.InstalledVersion = rec.Version
		}
		return row
	}
	broughtAlong := map[string]bool{}
	for _, t := range list {
		with, _ := t.Brought(list, folderForms(), nil)
		for _, w := range with {
			broughtAlong[w.ID] = broughtAlong[w.ID] || formStore(w).Required()
		}
	}
	rows := []TemplateFacts{}
	for _, t := range list {
		if broughtAlong[t.ID] || backend.Name() == llm.NoBackend && !t.Supports(backend.Name()) {
			continue
		}
		row := info(t)
		with, _ := t.Brought(list, folderForms(), nil)
		for _, w := range with {
			wi := info(w)
			switch {
			case formStore(w).Required():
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

func (a *App) PlanTemplate(id, as string) (TemplatePlan, error) {
	dir, err := product.Templates()
	if err != nil {
		return TemplatePlan{}, err
	}
	t, err := templates.Find(dir, id, promptStore, folderForms()...)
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
	if !t.Supports(backend.Name()) {
		return TemplatePlan{}, said.Errorf("%s works only with the %s backend, and llm.backend is %s: switch with `%s` first", t.ID, strings.Join(t.Backends, " or "), backend.Name(), said.Cmd("settings", "set", "llm.backend", t.Backends[0]))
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
		return TemplatePlan{}, fmt.Errorf("%q can't name a %s: lowercase letters, digits and dashes", plan.Name, t.Kind)
	}
	return plan, nil
}

func (a *App) bringing(all []templates.Template, t templates.Template) ([]templates.Template, error) {
	have := func(kind, name string) bool {
		i := slices.IndexFunc(stores, func(s Store) bool { return s.Noun() == kind })
		return i >= 0 && stores[i].Exists(a, name)
	}
	with, err := t.Brought(all, folderForms(), have)
	if err != nil {
		return nil, fmt.Errorf("%s: %w; add it first", t.ID, err)
	}
	var out []templates.Template
	for _, w := range with {
		switch {
		case slices.ContainsFunc(out, func(o templates.Template) bool { return o.ID == w.ID }):
			continue
		case !w.RunsHere() && formStore(w).Required():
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

func (a *App) InstallTemplate(ctx context.Context, w userfiles.Writers, plan TemplatePlan, values map[string]string, log io.Writer) (added []Added, warning string, err error) {
	t, name := plan.Template, plan.Name
	if !t.Folder() {
		path, err := a.installPrompt(w, t, name, values)
		if err != nil {
			return nil, "", err
		}
		if err := a.RecordInstall(name, t, nil); err != nil {
			warning = fmt.Sprintf("recording %s's install (so template updates can be offered): %v", name, err)
		}
		return []Added{{Kind: t.Kind, Name: name, Path: path, Text: formStore(t).installed(a, t.ID, name, path)}}, warning, nil
	}
	for _, with := range plan.With {
		one, err := a.installFolder(ctx, w, with, with.Name, values, log)
		if err != nil {
			a.uninstall(w, added)
			return nil, "", fmt.Errorf("installing the %s %s (%s), which %s needs: %w", with.Kind, with.Name, with.ID, t.ID, err)
		}
		one.Text = said.T("Installed the " + one.Kind + " " + one.Name + " (" + one.Path + "), which it needs, not trusted.")
		added = append(added, one)
	}
	one, err := a.installFolder(ctx, w, t, name, values, log)
	if err != nil {
		a.uninstall(w, added)
		return nil, "", err
	}
	one.Text = formStore(t).installed(a, t.ID, name, one.Path)
	for _, with := range plan.With {
		if err := a.RecordInstall(with.Name, with, values); err != nil {
			logf("templates: recording %s's install: %v", with.Name, err)
		}
	}
	if err := a.RecordInstall(name, t, values); err != nil {
		logf("templates: recording %s's install: %v", name, err)
	}
	return append(added, one), "", nil
}

func (a *App) uninstall(w userfiles.Writers, added []Added) {
	for _, x := range added {
		if s := a.storeHaving(x.Name); s != nil {
			_, _ = s.writer(w).Delete(s.folder(a.Layout), x.Name)
		}
	}
}

func (a *App) installPrompt(w userfiles.Writers, t templates.Template, name string, values map[string]string) (string, error) {
	if err := prompts.RequireOutcome(t.Prompt); err != nil {
		return "", fmt.Errorf("template %s: %w", t.ID, err)
	}
	src, err := os.ReadFile(t.Path)
	if err != nil {
		return "", err
	}
	parsed, err := automations.Parse(name, name+prompts.Ext, string(src))
	if err != nil {
		return "", fmt.Errorf("template %s: %w", t.ID, err)
	}
	section := parsed.Stored.Section
	defs := parsed.Settings()
	path, err := add(a, section, name, defs, false, func() (string, error) {
		st := settings.Store{Path: a.Layout.Config(), Extra: defs}
		for _, p := range t.Params {
			if v, ok := values[p.Name]; ok {
				if _, err := st.Set(settingKey(section, name, "params."+p.Name), v); err != nil {
					return "", err
				}
			}
		}
		return w.Hooks.Write(a.Layout.Automations(), name, name+prompts.Ext, src, false)
	})
	if err != nil {
		_ = (settings.Store{Path: a.Layout.Config()}).ResetPrefix(settingKey(section, name, ""))
	}
	return path, err
}

func (a *App) installFolder(ctx context.Context, w userfiles.Writers, t templates.Template, name string, values map[string]string, log io.Writer) (Added, error) {
	tmp, err := os.MkdirTemp("", "template-")
	if err != nil {
		return Added{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	desc, err := t.Stage(ctx, values, tmp, log)
	if err != nil {
		return Added{}, err
	}
	path, err := formStore(t).add(a, w, name, desc, false)
	return Added{Kind: t.Kind, Name: name, Path: path}, err
}
