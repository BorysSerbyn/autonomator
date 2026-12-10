package engine

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

type TemplateInfo struct {
	templates.Template
	RunsHere         bool            `json:"runsHere" desc:"RunsHere is false for templates for another OS (listed with --all)."`
	SupportsBackend  bool            `json:"supportsBackend" desc:"SupportsBackend is false for a template that doesn't work with the\nselected backend (llm.backend): installing it is refused."`
	Installed        bool            `json:"installed" desc:"Installed is true when one of its kind with the template's name exists\n(a routine of either kind, a hook, a stream)."`
	InstalledVersion string          `json:"installedVersion,omitempty" desc:"InstalledVersion is the version the one installed under its name came\nfrom, when it was installed from it and the template says one."`
	WithStream       *TemplateStream `json:"withStream,omitempty" desc:"WithStream is a hook template's stream template: installing the hook\ninstalls it too while it isn't installed, so the two are one choice.\nIts parameters are among the hook's (params) while it isn't\ninstalled. A stream template a hook comes with isn't listed on its\nown."`
}

type TemplateStream struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Params      []routines.Param `json:"params,omitempty"`
	Installed   bool             `json:"installed" desc:"Installed is true when the stream is there already: installing the\nhook then uses it."`
}

func (t TemplateInfo) Installable() bool { return t.RunsHere && t.SupportsBackend && !t.Installed }

func (a *App) Templates(all bool) ([]TemplateInfo, error) {
	dir, err := product.Templates()
	if err != nil {
		return nil, err
	}
	list, err := templates.List(dir)
	if err != nil {
		return nil, err
	}
	set, err := routines.Load(a.Layout.Routines())
	if err != nil {
		return nil, err
	}
	backend, err := a.Backend()
	if err != nil {
		return nil, err
	}
	withStream := map[string]templates.Template{}
	comesWithHook := map[string]bool{}
	for _, t := range list {
		if t.Kind != templates.KindHook {
			continue
		}
		if w, err := templates.StreamOf(list, t); err == nil {
			withStream[t.ID], comesWithHook[w.ID] = w, true
		}
	}
	records, _, err := a.installRecords(list)
	if err != nil {
		return nil, err
	}
	rows := []TemplateInfo{}
	for _, t := range list {
		if comesWithHook[t.ID] || backend.Name() == llm.NoBackend && !t.Supports(backend.Name()) {
			continue
		}
		row := TemplateInfo{Template: t, RunsHere: t.RunsHere(), SupportsBackend: t.Supports(backend.Name()),
			Installed: a.templateInstalled(set, t)}
		if rec, ok := records.Installs[t.Name]; ok && row.Installed && rec.Template == t.ID {
			row.InstalledVersion = rec.Version
		}
		if w, ok := withStream[t.ID]; ok {
			installed := streamStore.Exists(a.Layout, w.Name)
			row.WithStream = &TemplateStream{ID: w.ID, Name: w.Name, Description: w.Description, Params: w.Params, Installed: installed}
			row.RunsHere = row.RunsHere && (installed || w.RunsHere())
			if !installed {
				row.Params = hookAndStreamParams(t.Params, w.Params)
			}
		}
		if !all && !row.RunsHere {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func hookAndStreamParams(hook, stream []routines.Param) []routines.Param {
	out := slices.Clone(hook)
	for _, p := range stream {
		if !slices.ContainsFunc(out, func(q routines.Param) bool { return q.Name == p.Name }) {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) templateInstalled(set *routines.Set, t templates.Template) bool {
	if t.Kind == templates.KindRoutine {
		_, err := set.Find(t.Name)
		return err == nil
	}
	return a.installed(t.Kind, t.Name)
}

type TemplatePlan struct {
	Name     string
	Template templates.Template
	Stream   *templates.Template
	Params   []routines.Param
}

func (a *App) PlanTemplate(id, as string) (TemplatePlan, error) {
	plan, err := a.planTemplate(id)
	if err != nil {
		return TemplatePlan{}, err
	}
	plan.Name = cmp.Or(as, plan.Template.Name)
	if !routines.ValidName(plan.Name) {
		return TemplatePlan{}, fmt.Errorf("%q can't name a %s: lowercase letters, digits and dashes", plan.Name, plan.Template.Kind)
	}
	return plan, nil
}

func (a *App) planTemplate(id string) (TemplatePlan, error) {
	dir, err := product.Templates()
	if err != nil {
		return TemplatePlan{}, err
	}
	t, err := templates.Find(dir, id)
	if err != nil {
		return TemplatePlan{}, err
	}
	if !t.RunsHere() {
		return TemplatePlan{}, fmt.Errorf("%s runs on %s, not %s", t.ID, strings.Join(t.Platforms, ", "), routines.Platform())
	}
	backend, err := a.Backend()
	if err != nil {
		return TemplatePlan{}, err
	}
	if p := a.NoModel(); p != nil && t.NeedsModel() {
		return TemplatePlan{}, fmt.Errorf("%s runs on a model, and %w", t.ID, p.Err())
	}
	if !t.Supports(backend.Name()) {
		return TemplatePlan{}, fmt.Errorf("%s works only with the %s backend, and llm.backend is %s: switch with `%s settings set llm.backend %s` first",
			t.ID, strings.Join(t.Backends, " or "), backend.Name(), product.Command, t.Backends[0])
	}
	plan := TemplatePlan{Template: t, Params: slices.Clone(t.Params)}
	if t.Kind != templates.KindHook || streamStore.Exists(a.Layout, t.Stream) {
		return plan, nil
	}
	all, err := templates.List(dir)
	if err != nil {
		return TemplatePlan{}, err
	}
	w, err := templates.StreamOf(all, t)
	if err != nil {
		return TemplatePlan{}, fmt.Errorf("%s: %w; add the stream %s first", t.ID, err, t.Stream)
	}
	if !w.RunsHere() {
		return TemplatePlan{}, fmt.Errorf("%s listens to the stream %s, which runs on %s, not %s", t.ID, w.ID, strings.Join(w.Platforms, ", "), routines.Platform())
	}
	plan.Stream = &w
	plan.Params = hookAndStreamParams(t.Params, w.Params)
	return plan, nil
}

type Added struct {
	Kind string `json:"kind" jsonschema:"enum=program,enum=hook,enum=stream" desc:"Kind is program, hook or stream."`
	Name string `json:"name"`
	Path string `json:"path" desc:"Path is its file in the app's folders."`
}

func (a *App) InstallRoutineTemplate(plan TemplatePlan, values map[string]string) (path, warning string, err error) {
	t, name := plan.Template, plan.Name
	if err := routines.RequireOutcome(t.Routine); err != nil {
		return "", "", fmt.Errorf("template %s: %w", t.ID, err)
	}
	r := t.Routine
	r.Name = name
	if _, err = a.DisableNew(name, r.Settings()); err != nil {
		return "", "", err
	}
	undo := func() { _ = (settings.Store{Path: a.Layout.Config()}).ResetPrefix("routines." + name + ".") }
	st := settings.Store{Path: a.Layout.Config(), Extra: r.Settings()}
	for _, p := range t.Params {
		v, ok := values[p.Name]
		if !ok {
			continue
		}
		if _, err := st.Set("routines."+name+".params."+p.Name, v); err != nil {
			undo()
			return "", "", err
		}
	}
	if path, err = templates.Copy(t, a.Layout.Routines(), name); err != nil {
		undo()
		return "", "", err
	}
	if err := a.RecordInstall(name, t, nil); err != nil {
		warning = fmt.Sprintf("recording %s's install (so template updates can be offered): %v", name, err)
	}
	return path, warning, nil
}

func (a *App) InstallFolderTemplate(ctx context.Context, plan TemplatePlan, values map[string]string, log io.Writer) ([]Added, error) {
	name := plan.Name
	var added []Added
	if w := plan.Stream; w != nil {
		one, err := a.installFolder(ctx, *w, w.Name, values, log)
		if err != nil {
			return nil, fmt.Errorf("installing the stream %s (%s), which %s listens to: %w", w.Name, w.ID, plan.Template.ID, err)
		}
		added = append(added, one)
	}
	one, err := a.installFolder(ctx, plan.Template, name, values, log)
	if err != nil {
		if plan.Stream != nil {
			_, _ = streams.In(a.Layout.Streams()).Delete(plan.Stream.Name)
		}
		return nil, err
	}
	if w := plan.Stream; w != nil {
		if err := a.RecordInstall(w.Name, *w, values); err != nil {
			logf("templates: recording %s's install: %v", w.Name, err)
		}
	}
	if err := a.RecordInstall(name, plan.Template, values); err != nil {
		logf("templates: recording %s's install: %v", name, err)
	}
	return append(added, one), nil
}

func (a *App) installFolder(ctx context.Context, t templates.Template, name string, values map[string]string, log io.Writer) (Added, error) {
	tmp, err := os.MkdirTemp("", "template-")
	if err != nil {
		return Added{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	desc, err := t.Stage(ctx, values, tmp, log)
	if err != nil {
		return Added{}, err
	}
	s := storeOf(t.Kind)
	if s == nil || s.add == nil {
		return Added{}, fmt.Errorf("%s is a routine template, not a folder", t.ID)
	}
	path, err := s.add(a, name, desc, false)
	return Added{Kind: t.Kind, Name: name, Path: path}, err
}
