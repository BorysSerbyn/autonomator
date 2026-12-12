package engine

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

var folderForms = []templates.Form{programStore, hookStore, streamStore, externalAppStore}

func listTemplates(dir string) ([]templates.Template, error) {
	return templates.List(dir, llmStore, folderForms...)
}

func CheckTemplates(dir string) error { return templates.Check(dir, folderForms) }

func formStore(t templates.Template) *Store { return t.Form.(*Store) }

func init() {
	llmStore.installed = func(id, name, path string) string {
		return fmt.Sprintf("Installed %s as %q (%s), paused and not trusted.\nTry it: "+product.Command+" run %s --dry-run\n"+
			"Turn it on (trust it and run it on its schedule): "+product.Command+" routines trust %s --resume", id, name, path, name, name)
	}
	programStore.descFiles = []string{programs.DescriptionFile}
	programStore.read = func(t *templates.Template, path, text string) error {
		p, err := programs.Parse(t.Name, text)
		if err != nil {
			return err
		}
		t.Describe(p.Description)
		t.Apps, t.Executables = templates.AppNames(p), []string{programs.ExecutableBeside(path, text)}
		return nil
	}
	programStore.installed = func(id, name, path string) string {
		return fmt.Sprintf("Installed %s as the program %q (%s), paused and not trusted.\nTurn it on (trust it and run it on its schedule): "+
			product.Command+" routines trust %s --resume", id, name, path, name)
	}
	hookStore.descFiles = []string{hooks.DescriptionFile, hooks.PromptFile}
	hookStore.read = func(t *templates.Template, path, text string) error {
		h, err := hooks.Parse(t.Name, path, text)
		if err != nil {
			return err
		}
		if err := hooks.RequireOutcome(h); err != nil {
			return err
		}
		t.Describe(h.Description)
		t.Stream, t.On, t.Model = h.On.Stream, h.On.Type, h.Prompt != nil
		if h.Program != nil {
			t.Apps, t.Executables = templates.AppNames(*h.Program), []string{programs.ExecutableBeside(path, text)}
		}
		return nil
	}
	hookStore.installed = func(id, name, path string) string {
		return fmt.Sprintf("Installed %s as the hook %q (%s), off and not trusted.\nTurn it on (trust it and its stream, and listen): "+
			product.Command+" routines trust %s --resume", id, name, path, name)
	}
	streamStore.descFiles = []string{streams.DescriptionFile}
	streamStore.read = func(t *templates.Template, path, text string) error {
		parsed, err := streams.Parse(t.Name, text)
		if err != nil {
			return err
		}
		t.Describe(parsed.Description)
		t.Events = []string{}
		for _, e := range parsed.Events {
			t.Events = append(t.Events, e.Type)
		}
		t.Apps, t.Executables = templates.AppNames(parsed.Program), []string{programs.ExecutableBeside(path, text)}
		return nil
	}
	streamStore.installed = func(id, name, path string) string {
		return fmt.Sprintf("Installed %s as the stream %q (%s), not trusted: it runs once trusted, while a hook that's on listens to it.\n"+
			"Trusting a hook that listens to it trusts it too ("+product.Command+" routines trust <hook> --resume)", id, name, path)
	}
	externalAppStore.descFiles = []string{apps.DescriptionFile}
	externalAppStore.read = func(t *templates.Template, path, text string) error {
		d, err := apps.Parse(t.Name, text)
		if err != nil {
			return err
		}
		t.Describe(d.Description)
		t.Executables = []string{programs.Beside(path, d.Running), programs.Beside(path, d.Start), programs.Beside(path, d.Stop)}
		return nil
	}
	externalAppStore.installed = func(id, name, path string) string {
		return fmt.Sprintf("Installed %s as the app %q (%s), not trusted.\nTrust it: "+product.Command+" apps trust %s", id, name, path, name)
	}
}

type TemplateInfo struct {
	templates.Template
	RunsHere         bool          `json:"runsHere" desc:"RunsHere is false for templates for another OS (listed with --all)."`
	SupportsBackend  bool          `json:"supportsBackend" desc:"SupportsBackend is false for a template that doesn't work with the\nselected backend (llm.backend): installing it is refused."`
	Installed        bool          `json:"installed" desc:"Installed is true when one of its kind with the template's name exists\n(a routine of either kind, a hook, a stream)."`
	InstalledVersion string        `json:"installedVersion,omitempty" desc:"InstalledVersion is the version the one installed under its name came\nfrom, when it was installed from it and the template says one."`
	WithApps         []string      `json:"withApps,omitempty" desc:"WithApps are the apps it needs that aren't installed and that a\ntemplate is: installing it installs them too (untrusted, as apps add\nwould)."`
	WithStream       *TemplateInfo `json:"withStream,omitempty" desc:"WithStream is a hook template's stream template: installing the hook\ninstalls it too while it isn't installed, so the two are one choice.\nIts parameters are among the hook's (params) while it isn't\ninstalled. A stream template a hook comes with isn't listed on its\nown."`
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
	comesWithHook := map[string]bool{}
	for _, t := range list {
		if t.Stream == "" {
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
			Installed: formStore(t).Exists(a.Layout, t.Name)}
		if rec, ok := records.Installs[t.Name]; ok && row.Installed && rec.Template == t.ID {
			row.InstalledVersion = rec.Version
		}
		for _, d := range a.missingApps(list, t) {
			row.WithApps = append(row.WithApps, d.Name)
		}
		if w, ok := withStream[t.ID]; ok {
			installed := streamStore.Exists(a.Layout, w.Name)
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

func templateParams(params []routines.Param, with ...templates.Template) []routines.Param {
	out := slices.Clone(params)
	for _, w := range with {
		for _, p := range w.Params {
			if !slices.ContainsFunc(out, func(q routines.Param) bool { return q.Name == p.Name }) {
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
			i := slices.IndexFunc(all, func(x templates.Template) bool { return x.Form == externalAppStore && x.Name == name && x.RunsHere() })
			if i >= 0 && !externalAppStore.Exists(a.Layout, name) && !slices.ContainsFunc(out, func(x templates.Template) bool { return x.Name == name }) {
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
	Params   []routines.Param
}

func (a *App) PlanTemplate(id, as string) (TemplatePlan, error) {
	dir, err := product.Templates()
	if err != nil {
		return TemplatePlan{}, err
	}
	t, err := templates.Find(dir, id, llmStore, folderForms...)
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
	if t.Stream != "" && !streamStore.Exists(a.Layout, t.Stream) {
		w, err := templates.StreamOf(all, t)
		if err != nil {
			return TemplatePlan{}, fmt.Errorf("%s: %w; add the stream %s first", t.ID, err, t.Stream)
		}
		if !w.RunsHere() {
			return TemplatePlan{}, fmt.Errorf("%s listens to the stream %s, which runs on %s, not %s", t.ID, w.ID, strings.Join(w.Platforms, ", "), routines.Platform())
		}
		plan.With = append(plan.With, w)
		brings = append(brings, w)
	}
	plan.With = append(a.missingApps(all, brings...), plan.With...)
	plan.Params = templateParams(t.Params, plan.With...)
	if !routines.ValidName(plan.Name) {
		return TemplatePlan{}, fmt.Errorf("%q can't name a %s: lowercase letters, digits and dashes", plan.Name, t.Kind)
	}
	return plan, nil
}

type Added struct {
	Kind string `json:"kind" jsonschema:"enum=program,enum=hook,enum=stream,enum=app" desc:"Kind is program, hook, stream or app."`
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
		return []Added{{Kind: t.Kind, Name: name, Path: path, Text: llmStore.installed(t.ID, name, path)}}, warning, nil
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
			_, _ = s.remove(s.dir(a.Layout), x.Name)
		}
	}
}

func (a *App) installRoutine(t templates.Template, name string, values map[string]string) (string, error) {
	if err := routines.RequireOutcome(t.Routine); err != nil {
		return "", fmt.Errorf("template %s: %w", t.ID, err)
	}
	r := t.Routine
	r.Name = name
	if _, err := a.DisableNew(name, routineSettings(r)); err != nil {
		return "", err
	}
	undo := func() { _ = (settings.Store{Path: a.Layout.Config()}).ResetPrefix(llmStore.Key(name, "")) }
	st := settings.Store{Path: a.Layout.Config(), Extra: routineSettings(r)}
	for _, p := range t.Params {
		v, ok := values[p.Name]
		if !ok {
			continue
		}
		if _, err := st.Set(llmStore.Key(name, "params."+p.Name), v); err != nil {
			undo()
			return "", err
		}
	}
	path, err := templates.Copy(t, a.Layout.Routines(), name)
	if err != nil {
		undo()
	}
	return path, err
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
