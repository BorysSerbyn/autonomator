package engine

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

func folderForms() []templates.Form { return []templates.Form{Routines, Streams, Apps} }

func listTemplates(dir string) ([]templates.Template, error) {
	return templates.List(dir, Routines, folderForms()...)
}

func CheckTemplates(dir string) error { return templates.Check(dir, folderForms()) }

func formStore(t templates.Template) Store { return t.Form.(Store) }

type TemplateInfo struct {
	templates.Template
	RunsHere         bool          `json:"runsHere" desc:"RunsHere is false for templates for another OS (listed with --all)."`
	SupportsBackend  bool          `json:"supportsBackend" desc:"SupportsBackend is false for a template that doesn't work with the\nselected backend (llm.backend): installing it is refused."`
	Installed        bool          `json:"installed" desc:"Installed is true when one of its kind with the template's name exists\n(a routine, a stream, an app)."`
	InstalledVersion string        `json:"installedVersion,omitempty" desc:"InstalledVersion is the version the one installed under its name came\nfrom, when it was installed from it and the template says one."`
	WithApps         []string      `json:"withApps,omitempty" desc:"WithApps are the apps it needs that aren't installed and that a\ntemplate is: installing it installs them too (untrusted, as apps add\nwould)."`
	WithStream       *TemplateInfo `json:"withStream,omitempty" desc:"WithStream is the stream template of a routine template on events:\ninstalling the routine installs it too while it isn't installed, so the\ntwo are one choice. Its parameters are among the routine's (params)\nwhile it isn't installed. A stream template a routine comes with isn't\nlisted on its own."`
}

func (t TemplateInfo) Installable() bool { return t.RunsHere && t.SupportsBackend && !t.Installed }

func (a *App) Templates(all bool) ([]TemplateInfo, error) {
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
	withStream := map[string]templates.Template{}
	comesWithRoutine := map[string]bool{}
	for _, t := range list {
		if t.Stream == "" {
			continue
		}
		if w, err := templates.StreamOf(list, t); err == nil {
			withStream[t.ID], comesWithRoutine[w.ID] = w, true
		}
	}
	records, _, err := a.installRecords(list)
	if err != nil {
		return nil, err
	}
	rows := []TemplateInfo{}
	for _, t := range list {
		if comesWithRoutine[t.ID] || backend.Name() == llm.NoBackend && !t.Supports(backend.Name()) {
			continue
		}
		row := TemplateInfo{Template: t, RunsHere: t.RunsHere(), SupportsBackend: t.Supports(backend.Name()),
			Installed: formStore(t).Exists(a.Layout, t.Name)}
		if rec, ok := records.Installs[t.Name]; ok && row.Installed && rec.Template == t.ID {
			row.InstalledVersion = rec.Version
		}
		for _, d := range a.missingApps(list, t) {
			row.WithApps = append(row.WithApps, d.Name)
		}
		if w, ok := withStream[t.ID]; ok {
			installed := Streams.Exists(a.Layout, w.Name)
			row.WithStream = &TemplateInfo{Template: w, RunsHere: w.RunsHere(), SupportsBackend: w.Supports(backend.Name()), Installed: installed}
			row.RunsHere = row.RunsHere && (installed || w.RunsHere())
			if !installed {
				row.Params = templateParams(t.Params, w)
			}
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

func (a *App) missingApps(all []templates.Template, ts ...templates.Template) []templates.Template {
	var out []templates.Template
	for _, t := range ts {
		for _, name := range t.Apps {
			i := slices.IndexFunc(all, func(x templates.Template) bool { return x.Form == Apps && x.Name == name && x.RunsHere() })
			if i >= 0 && !Apps.Exists(a.Layout, name) && !slices.ContainsFunc(out, func(x templates.Template) bool { return x.Name == name }) {
				out = append(out, all[i])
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
	t, err := templates.Find(dir, id, Routines, folderForms()...)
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
		return TemplatePlan{}, fmt.Errorf("%s works only with the %s backend, and llm.backend is %s: switch with `%s settings set llm.backend %s` first",
			t.ID, strings.Join(t.Backends, " or "), backend.Name(), product.Command, t.Backends[0])
	}
	plan := TemplatePlan{Name: cmp.Or(as, t.Name), Template: t}
	all, err := listTemplates(dir)
	if err != nil {
		return TemplatePlan{}, err
	}
	brings := []templates.Template{t}
	if t.Stream != "" && !Streams.Exists(a.Layout, t.Stream) {
		w, err := templates.StreamOf(all, t)
		if err != nil {
			return TemplatePlan{}, fmt.Errorf("%s: %w; add the stream %s first", t.ID, err, t.Stream)
		}
		if !w.RunsHere() {
			return TemplatePlan{}, fmt.Errorf("%s listens to the stream %s, which runs on %s, not %s", t.ID, w.ID, strings.Join(w.Platforms, ", "), prompts.Platform())
		}
		plan.With = append(plan.With, w)
		brings = append(brings, w)
	}
	plan.With = append(a.missingApps(all, brings...), plan.With...)
	plan.Params = templateParams(t.Params, plan.With...)
	if !names.Valid(plan.Name) {
		return TemplatePlan{}, fmt.Errorf("%q can't name a %s: lowercase letters, digits and dashes", plan.Name, t.Kind)
	}
	return plan, nil
}

type Added struct {
	Kind string `json:"kind" jsonschema:"enum=routine,enum=stream,enum=app" desc:"Kind is routine, stream or app."`
	Name string `json:"name"`
	Path string `json:"path" desc:"Path is its file in the app's folders."`
	Text string `json:"-"`
}

func (a *App) InstallTemplate(ctx context.Context, plan TemplatePlan, values map[string]string, log io.Writer) (added []Added, warning string, err error) {
	t, name := plan.Template, plan.Name
	if !t.Folder() {
		path, err := a.installRoutine(t, name, values)
		if err != nil {
			return nil, "", err
		}
		if err := a.RecordInstall(name, t, nil); err != nil {
			warning = fmt.Sprintf("recording %s's install (so template updates can be offered): %v", name, err)
		}
		return []Added{{Kind: t.Kind, Name: name, Path: path, Text: Routines.installed(t.ID, name, path)}}, warning, nil
	}
	for _, with := range plan.With {
		one, err := a.installFolder(ctx, with, with.Name, values, log)
		if err != nil {
			a.uninstall(added)
			return nil, "", fmt.Errorf("installing the %s %s (%s), which %s needs: %w", with.Kind, with.Name, with.ID, t.ID, err)
		}
		one.Text = fmt.Sprintf("Installed the %s %s (%s), which it needs, not trusted.", one.Kind, one.Name, one.Path)
		added = append(added, one)
	}
	one, err := a.installFolder(ctx, t, name, values, log)
	if err != nil {
		a.uninstall(added)
		return nil, "", err
	}
	one.Text = formStore(t).installed(t.ID, name, one.Path)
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

func (a *App) uninstall(added []Added) {
	for _, x := range added {
		if s := a.storeHaving(x.Name); s != nil {
			_, _ = s.remove(a.Layout, x.Name)
		}
	}
}

func (a *App) installRoutine(t templates.Template, name string, values map[string]string) (string, error) {
	if err := prompts.RequireOutcome(t.Prompt); err != nil {
		return "", fmt.Errorf("template %s: %w", t.ID, err)
	}
	src, err := os.ReadFile(t.Path)
	if err != nil {
		return "", err
	}
	parsed, err := routines.Parse(name, routines.PromptFile, string(src))
	if err != nil {
		return "", fmt.Errorf("template %s: %w", t.ID, err)
	}
	defs := parsed.Settings(Routines.Key(name, ""))
	r, err := add(a, Routines, name, defs, false, func() (routines.Routine, error) {
		st := settings.Store{Path: a.Layout.Config(), Extra: defs}
		for _, p := range t.Params {
			if v, ok := values[p.Name]; ok {
				if _, err := st.Set(Routines.Key(name, "params."+p.Name), v); err != nil {
					return routines.Routine{}, err
				}
			}
		}
		return routines.In(a.Layout.Routines()).Write(name, routines.PromptFile, src, false)
	})
	if err != nil {
		_ = (settings.Store{Path: a.Layout.Config()}).ResetPrefix(Routines.Key(name, ""))
	}
	return r.Path, err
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
	path, err := formStore(t).add(a, name, desc, false)
	return Added{Kind: t.Kind, Name: name, Path: path}, err
}
