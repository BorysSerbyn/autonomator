package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

type TemplateInfo struct {
	templates.Template
	RunsHere         bool             `json:"runsHere" desc:"RunsHere is false for templates for another OS (listed with --all)."`
	SupportsBackend  bool             `json:"supportsBackend" desc:"SupportsBackend is false for a template that doesn't work with the\nselected backend (llm.backend): installing it is refused."`
	Installed        bool             `json:"installed" desc:"Installed is true when one of its kind with the template's name exists\n(a routine of either kind, a hook, a watcher)."`
	InstalledVersion string           `json:"installedVersion,omitempty" desc:"InstalledVersion is the version the one installed under its name came\nfrom, when it was installed from it and the template says one."`
	WithWatcher      *TemplateWatcher `json:"withWatcher,omitempty" desc:"WithWatcher is a hook template's watcher template: installing the hook\ninstalls it too while it isn't installed, so the two are one choice.\nIts parameters are among the hook's (params) while it isn't\ninstalled. A watcher template a hook comes with isn't listed on its\nown."`
}

type TemplateWatcher struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Params      []routines.Param `json:"params,omitempty"`
	Installed   bool             `json:"installed" desc:"Installed is true when the watcher is there already: installing the\nhook then uses it."`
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
	withWatcher := map[string]templates.Template{}
	comesWithHook := map[string]bool{}
	for _, t := range list {
		if t.Kind != templates.KindHook {
			continue
		}
		if w, err := templates.WatcherOf(list, t); err == nil {
			withWatcher[t.ID], comesWithHook[w.ID] = w, true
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
		if w, ok := withWatcher[t.ID]; ok {
			installed := watcherStore.Exists(a.Layout, w.Name)
			row.WithWatcher = &TemplateWatcher{ID: w.ID, Name: w.Name, Description: w.Description, Params: w.Params, Installed: installed}
			row.RunsHere = row.RunsHere && (installed || w.RunsHere())
			if !installed {
				row.Params = hookAndWatcherParams(t.Params, w.Params)
			}
		}
		if !all && !row.RunsHere {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func hookAndWatcherParams(hook, watcher []routines.Param) []routines.Param {
	out := slices.Clone(hook)
	for _, p := range watcher {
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
	Template templates.Template
	Watcher  *templates.Template
	Params   []routines.Param
}

func (a *App) PlanTemplate(id string) (TemplatePlan, error) {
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
	if t.Kind != templates.KindHook || watcherStore.Exists(a.Layout, t.Watcher) {
		return plan, nil
	}
	all, err := templates.List(dir)
	if err != nil {
		return TemplatePlan{}, err
	}
	w, err := templates.WatcherOf(all, t)
	if err != nil {
		return TemplatePlan{}, fmt.Errorf("%s: %w; add the watcher %s first", t.ID, err, t.Watcher)
	}
	if !w.RunsHere() {
		return TemplatePlan{}, fmt.Errorf("%s listens to the watcher %s, which runs on %s, not %s", t.ID, w.ID, strings.Join(w.Platforms, ", "), routines.Platform())
	}
	plan.Watcher = &w
	plan.Params = hookAndWatcherParams(t.Params, w.Params)
	return plan, nil
}

type Added struct {
	Kind string `json:"kind" jsonschema:"enum=program,enum=hook,enum=watcher" desc:"Kind is program, hook or watcher."`
	Name string `json:"name"`
	Path string `json:"path" desc:"Path is its file in the app's folders."`
}

func (a *App) InstallFolderTemplate(ctx context.Context, plan TemplatePlan, name string, values map[string]string, log io.Writer) ([]Added, error) {
	var added []Added
	if w := plan.Watcher; w != nil {
		one, err := a.installFolder(ctx, *w, w.Name, values, log)
		if err != nil {
			return nil, fmt.Errorf("installing the watcher %s (%s), which %s listens to: %w", w.Name, w.ID, plan.Template.ID, err)
		}
		added = append(added, one)
	}
	one, err := a.installFolder(ctx, plan.Template, name, values, log)
	if err != nil {
		if plan.Watcher != nil {
			_, _ = watchers.In(a.Layout.Watchers()).Delete(plan.Watcher.Name)
		}
		return nil, err
	}
	if w := plan.Watcher; w != nil {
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
