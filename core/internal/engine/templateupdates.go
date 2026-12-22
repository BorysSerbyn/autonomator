package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

const (
	EditedNo      = "no"
	EditedYes     = "yes"
	EditedUnknown = "unknown"
)

type TemplateUpdate struct {
	Name             string   `json:"name" desc:"Name is what it's installed as, Kind what it is."`
	Kind             string   `json:"kind" jsonschema:"enum=routine,enum=hook,enum=stream,enum=app"`
	Template         string   `json:"template" desc:"Template is the template's ID; InstalledVersion the version it was\ninstalled at and Version the template's now (\"\" for none), Changes\nwhat the template says changed."`
	InstalledVersion string   `json:"installedVersion,omitempty"`
	Version          string   `json:"version,omitempty"`
	Changes          string   `json:"changes,omitempty"`
	Edited           string   `json:"edited" jsonschema:"enum=no,enum=yes,enum=unknown" desc:"Edited is whether my copy changed since it was installed: no, yes, or\nunknown (installed before installs were recorded, and not the\ntemplate's content then); overriding it replaces my edits."`
	Skipped          bool     `json:"skipped,omitempty" desc:"Skipped is that I chose not to take this change (listed with --all)."`
	Blocked          string   `json:"blocked,omitempty" desc:"Blocked says why it can't be overridden (\"\" when it can): installing\nthe template again is the way then."`
	With             []string `json:"with,omitempty" desc:"With are installs overridden with it: the stream it listens to,\nwhose template changed too."`
}

type Overridden struct {
	Name    string `json:"name"`
	Kind    string `json:"kind" jsonschema:"enum=routine,enum=hook,enum=stream,enum=app"`
	Version string `json:"version,omitempty"`
	Trusted bool   `json:"trusted" desc:"Trusted is whether it's trusted now: kept when it was before."`
}

func (a *App) installStore() installs.Store {
	return installs.Store{Path: a.Layout.TemplateInstalls()}
}

func (a *App) RecordInstall(name string, t templates.Template, values map[string]string) error {
	h, err := a.installedHash(name)
	if err != nil {
		return err
	}
	rec := installs.Record{Template: t.ID, Version: t.Version, Hash: t.Hash, Installed: h}
	if t.Folder() && len(t.Params) > 0 {
		rec.Values = map[string]string{}
		for _, p := range t.Params {
			if v, ok := values[p.Name]; ok {
				rec.Values[p.Name] = v
			}
		}
	}
	return a.change(&installRecorded{Name: name, Record: rec})
}

type installRecorded struct {
	Name   string
	Record installs.Record
}

func (c *installRecorded) apply(g *graph) (effect, error) {
	return changed(), g.app.installStore().Set(c.Name, c.Record)
}

type updatesSkipped struct {
	Hashes map[string]string
	Was    map[string]installs.Record
}

func (c *updatesSkipped) apply(g *graph) (effect, error) {
	return changed(), g.app.installStore().Change(func(cur *installs.File) error {
		for n, h := range c.Hashes {
			rec, ok := cur.Installs[n]
			if !ok {
				rec = c.Was[n]
			}
			rec.Skipped = h
			cur.Installs[n] = rec
		}
		return nil
	})
}

func (a *App) forgetInstall(name string) error { return a.installStore().Forget(name) }

var forgetInstall = forgetter{forget: func(g *graph, d deletion) (effect, error) {
	_ = g.app.forgetInstall(d.name)
	return changed(), nil
}}

func (a *App) installedHash(name string) (string, error) {
	s := a.Layout.storeHaving(name)
	if s == nil {
		return "", fmt.Errorf("nothing named %q is installed", name)
	}
	return s.hash(a.Layout, name)
}

var shippedOnce = struct {
	sync.Mutex
	keep bool
	by   map[string][]templates.Template
}{by: map[string][]templates.Template{}}

func keepShipped() (forget func()) {
	shippedOnce.Lock()
	defer shippedOnce.Unlock()
	shippedOnce.keep = true
	return func() {
		shippedOnce.Lock()
		defer shippedOnce.Unlock()
		shippedOnce.keep, shippedOnce.by = false, map[string][]templates.Template{}
	}
}

func shipped() ([]templates.Template, error) {
	dir, err := product.Templates()
	if err != nil {
		return nil, err
	}
	shippedOnce.Lock()
	defer shippedOnce.Unlock()
	if list, ok := shippedOnce.by[dir]; ok {
		return slices.Clone(list), nil
	}
	list, err := listTemplates(dir)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(t templates.Template) bool { return !t.RunsHere() })
	if shippedOnce.keep {
		shippedOnce.by[dir] = list
	}
	return slices.Clone(list), nil
}

func (a *App) installRecords(list []templates.Template) (f *installs.File, matched []string, err error) {
	if f, err = a.installStore().Load(); err != nil {
		return nil, nil, err
	}
	byName := map[string][]templates.Template{}
	for _, t := range list {
		byName[t.Name] = append(byName[t.Name], t)
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		if _, ok := f.Installs[name]; ok {
			continue
		}
		if rec, ok := a.match(name, byName[name]); ok {
			f.Installs[name] = rec
			matched = append(matched, name)
		}
	}
	return f, matched, nil
}

func (a *App) match(name string, cands []templates.Template) (installs.Record, bool) {
	s := a.Layout.storeHaving(name)
	same := slices.DeleteFunc(slices.Clone(cands), func(t templates.Template) bool { return formStore(t) != s })
	if len(same) == 0 {
		return installs.Record{}, false
	}
	cur, err := a.installedHash(name)
	if err != nil {
		return installs.Record{}, false
	}
	for _, t := range same {
		if alike, err := a.sameAsTemplate(t, name, cur); err == nil && alike {
			return installs.Record{Template: t.ID, Version: t.Version, Hash: t.Hash, Installed: cur, Matched: true}, true
		}
	}
	if len(same) > 1 && !same[0].Folder() {
		section := s.section()
		if x, err := s.read(a.Layout, name, &programs.Checksums{}); err == nil {
			section = x.Section()
		}
		same = slices.DeleteFunc(slices.Clone(same), func(t templates.Template) bool { return !a.paramsSet(section, name, t) })
	}
	if len(same) > 1 {
		if mine := slices.DeleteFunc(slices.Clone(same), func(t templates.Template) bool { return t.Project == "" }); len(mine) == 1 {
			same = mine
		}
	}
	if len(same) != 1 {
		return installs.Record{}, false
	}
	return installs.Record{Template: same[0].ID, Matched: true}, true
}

func (a *App) sameAsTemplate(t templates.Template, name, cur string) (bool, error) {
	if !t.Folder() {
		return cur == t.Hash || a.sameButVersion(t, name), nil
	}
	if t.Build != nil {
		return false, nil
	}
	tmp, err := os.MkdirTemp("", "template-")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	desc, err := t.Stage(context.Background(), nil, tmp, io.Discard)
	if err != nil {
		return false, err
	}
	if filepath.Ext(desc) == prompts.Ext {
		staged, err := templates.FileHash(desc)
		return err == nil && staged == cur, err
	}
	if named := filepath.Join(filepath.Dir(desc), t.Form.DescriptionFiles()[0]); named != desc {
		if err := os.Rename(desc, named); err != nil {
			return false, err
		}
	}
	staged, err := dirHash(filepath.Dir(desc))
	return err == nil && staged == cur, err
}

func (a *App) sameButVersion(t templates.Template, name string) bool {
	mine, err := os.ReadFile(formStore(t).file(a.Layout, name))
	if err != nil {
		return false
	}
	return withoutVersion(string(mine)) == withoutVersion(t.Source)
}

func withoutVersion(src string) string {
	lines := strings.Split(src, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool {
		return strings.HasPrefix(l, prompts.Namespace+".version:") || strings.HasPrefix(l, prompts.Namespace+".changes:")
	}), "\n")
}

func (a *App) paramsSet(section, name string, t templates.Template) bool {
	set := 0
	for _, p := range t.Params {
		def := p.Setting(settingKey(section, name, ""))
		if s, err := (settings.Store{Path: a.Layout.Config(), Extra: []settings.Setting{def}}).Get(def.Key); err == nil && !s.IsDefault {
			set++
		}
	}
	prefix := settingKey(section, name, "params.")
	all, err := (settings.Store{Path: a.Layout.Config()}).RawKeys()
	if err != nil {
		return false
	}
	have := 0
	for _, k := range all {
		if strings.HasPrefix(k, prefix) {
			have++
		}
	}
	return set == len(t.Params) && have == set
}

const matchingInstalls = "match what's installed to its templates"

func matchInstalls(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	if product.TemplatesDir == "" {
		return nil, nil
	}
	list, err := shipped()
	if err != nil {
		return nil, err
	}
	f, matched, err := a.installRecords(list)
	if err != nil || len(matched) == 0 {
		return nil, err
	}
	c := &installsMatched{Records: map[string]installs.Record{}}
	for _, n := range matched {
		c.Records[n] = f.Installs[n]
	}
	return []Mutation{c}, nil
}

type installsMatched struct{ Records map[string]installs.Record }

func (c *installsMatched) apply(g *graph) (effect, error) {
	return changed(), g.app.installStore().Change(func(cur *installs.File) error {
		for n, rec := range c.Records {
			if _, ok := cur.Installs[n]; !ok {
				cur.Installs[n] = rec
			}
		}
		return nil
	})
}

type templateUpdatesAsked struct{ All bool }

func (a *App) TemplateUpdates(ctx context.Context, all bool) ([]TemplateUpdate, error) {
	return requested[[]TemplateUpdate](ctx, a, &templateUpdatesAsked{all}, io.Discard)
}

func (q *templateUpdatesAsked) answer(_ context.Context, g *graph) (any, error) {
	return g.app.templateUpdates(q.All)
}

func (a *App) templateUpdates(all bool) ([]TemplateUpdate, error) {
	list, err := shipped()
	if err != nil {
		return nil, err
	}
	f, _, err := a.installRecords(list)
	if err != nil {
		return nil, err
	}
	byID := map[string]templates.Template{}
	for _, t := range list {
		byID[t.ID] = t
	}
	backend, err := a.Backend()
	if err != nil {
		return nil, err
	}
	out := []TemplateUpdate{}
	for name, rec := range f.Installs {
		t, ok := byID[rec.Template]
		if !ok || t.Hash == rec.Hash || a.graph.at(formStore(t), name) == nil {
			continue
		}
		skipped := rec.Skipped == t.Hash
		if skipped && !all {
			continue
		}
		u := TemplateUpdate{Name: name, Kind: t.Kind, Template: t.ID, InstalledVersion: rec.Version, Version: t.Version,
			Changes: t.Changes, Edited: EditedUnknown, Skipped: skipped}
		if rec.Installed != "" {
			u.Edited = EditedNo
			if cur, err := a.installedHash(name); err != nil || cur != rec.Installed {
				u.Edited = EditedYes
			}
		}
		u.Blocked = a.blocked(name, t, rec, backend.Name())
		for _, id := range t.With {
			w, ok := byID[id]
			if !ok || !formStore(w).Required() {
				continue
			}
			if rec, ok := f.Installs[w.Name]; ok && rec.Template == id && w.Hash != rec.Hash && a.graph.at(formStore(w), w.Name) != nil {
				u.With = append(u.With, w.Name)
			}
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (a *App) blocked(name string, t templates.Template, rec installs.Record, backend string) string {
	if !t.Supports(backend) {
		return fmt.Sprintf("the new version works only with the %s backend", strings.Join(t.Backends, " or "))
	}
	var missing []string
	for _, p := range t.Params {
		if !p.Required {
			continue
		}
		if !t.Folder() {
			def := p.Setting(settingKey(a.graph.sectionOf(name), name, ""))
			if s, err := a.settingsWith([]settings.Setting{def}).Get(def.Key); err == nil && !s.IsDefault {
				continue
			}
		} else if _, ok := rec.Values[p.Name]; ok {
			continue
		}
		missing = append(missing, p.Name)
	}
	if len(missing) > 0 {
		return "the new version needs a value for " + strings.Join(missing, ", ") + ": install it again"
	}
	return ""
}

type templatesSkipAct struct{ Names []string }

func (a *App) SkipTemplateUpdates(names []string) error {
	_, err := requested[any](context.Background(), a, &templatesSkipAct{names}, io.Discard)
	return err
}

func (a *App) skipTemplateUpdates(names []string) error {
	ups, err := a.templateUpdates(true)
	if err != nil {
		return err
	}
	list, err := shipped()
	if err != nil {
		return err
	}
	f, _, err := a.installRecords(list)
	if err != nil {
		return err
	}
	c := &updatesSkipped{Hashes: map[string]string{}, Was: map[string]installs.Record{}}
	for _, n := range names {
		i := slices.IndexFunc(ups, func(u TemplateUpdate) bool { return u.Name == n })
		if i < 0 {
			return fmt.Errorf("%s has no template update", n)
		}
		t, err := findShipped(list, ups[i].Template)
		if err != nil {
			return err
		}
		c.Hashes[n], c.Was[n] = t.Hash, f.Installs[n]
	}
	return a.change(c)
}

func findShipped(list []templates.Template, id string) (templates.Template, error) {
	for _, t := range list {
		if t.ID == id {
			return t, nil
		}
	}
	return templates.Template{}, fmt.Errorf("no template %s", id)
}

type templatesOverrideAct struct{ Names []string }

func (a *App) OverrideFromTemplates(ctx context.Context, names []string, log io.Writer) ([]Overridden, error) {
	return requested[[]Overridden](ctx, a, &templatesOverrideAct{names}, log)
}

func (a *App) overrideFromTemplates(ctx context.Context, names []string, log io.Writer) ([]Overridden, error) {
	ups, err := a.templateUpdates(true)
	if err != nil {
		return nil, err
	}
	list, err := shipped()
	if err != nil {
		return nil, err
	}
	f, _, err := a.installRecords(list)
	if err != nil {
		return nil, err
	}
	var order []string
	for _, n := range names {
		i := slices.IndexFunc(ups, func(u TemplateUpdate) bool { return u.Name == n })
		if i < 0 {
			return nil, fmt.Errorf("%s has no template update", n)
		}
		if ups[i].Blocked != "" {
			return nil, fmt.Errorf("%s: %s", n, ups[i].Blocked)
		}
		for _, w := range ups[i].With {
			if !slices.Contains(order, w) {
				order = append(order, w)
			}
		}
		if !slices.Contains(order, n) {
			order = append(order, n)
		}
	}
	var done []Overridden
	for _, n := range order {
		rec := f.Installs[n]
		t, err := findShipped(list, rec.Template)
		if err != nil {
			return done, err
		}
		o, err := a.override(ctx, n, t, rec, log)
		if err != nil {
			return done, fmt.Errorf("overriding %s with %s: %w", n, t.ID, err)
		}
		done = append(done, o)
	}
	return done, nil
}

func (a *App) override(ctx context.Context, name string, t templates.Template, rec installs.Record, log io.Writer) (Overridden, error) {
	trusted, err := a.trustedNow(name)
	if err != nil {
		return Overridden{}, err
	}
	if err := a.replaceFrom(ctx, name, t, rec, log); err != nil {
		return Overridden{}, err
	}
	if trusted {
		if err := a.trustNow(name); err != nil {
			return Overridden{}, fmt.Errorf("it's replaced, but trusting it again failed: %w", err)
		}
	}
	h, err := a.installedHash(name)
	if err != nil {
		return Overridden{}, err
	}
	nrec := installs.Record{Template: t.ID, Version: t.Version, Hash: t.Hash, Installed: h, Values: rec.Values}
	if err := a.change(&installRecorded{Name: name, Record: nrec}); err != nil {
		return Overridden{}, err
	}
	return Overridden{Name: name, Kind: t.Kind, Version: t.Version, Trusted: trusted}, nil
}

func (a *App) replaceFrom(ctx context.Context, name string, t templates.Template, rec installs.Record, log io.Writer) error {
	if !t.Folder() {
		src, err := os.ReadFile(t.Path)
		if err != nil {
			return err
		}
		x, err := promptOf(t, name, src)
		if err == nil {
			err = a.written(x, "", true, false)
		}
		return err
	}
	tmp, err := os.MkdirTemp("", "template-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	desc, err := t.Stage(ctx, rec.Values, tmp, log)
	if err == nil {
		_, err = a.define(ctx, formStore(t), name, desc, "", true)
	}
	return err
}

func (a *App) trustedNow(name string) (bool, error) {
	o, _, err := a.graph.installation(name)
	if err != nil {
		return false, err
	}
	return reviewOf(o).Trusted, nil
}

func (a *App) trustNow(name string) error {
	o, _, err := a.graph.installation(name)
	if err != nil {
		return err
	}
	return a.trustWith(map[string]trust.Approval{name: reviewOf(o).Approval})
}
