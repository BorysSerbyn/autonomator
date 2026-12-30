package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

const (
	EditedNo      = "no"
	EditedYes     = "yes"
	EditedUnknown = "unknown"
)

type TemplateUpdate struct {
	ID               string   `json:"id" desc:"ID names it for override and skip, as what it is and its name\n(\"plugin:cogsworth\"): a plugin and a dataset can have the same name."`
	Name             string   `json:"name" desc:"Name is what it's installed as, Kind what it is."`
	Kind             string   `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=stream,enum=app,enum=plugin,enum=dataset"`
	Template         string   `json:"template" desc:"Template is the template's ID; InstalledVersion the version it was\ninstalled at and Version the template's now (\"\" for none), Changes\nwhat the template says changed."`
	InstalledVersion string   `json:"installedVersion,omitempty"`
	Version          string   `json:"version,omitempty"`
	Changes          string   `json:"changes,omitempty"`
	Edited           string   `json:"edited" jsonschema:"enum=no,enum=yes,enum=unknown" desc:"Edited is whether my copy changed since it was installed: no, yes, or\nunknown (installed before installs were recorded, and not the\ntemplate's content then); overriding it replaces my edits. For a plugin\nit's told by its plugin.yaml and the files that names."`
	Skipped          bool     `json:"skipped,omitempty" desc:"Skipped is that I chose not to take this change (listed with --all)."`
	Blocked          string   `json:"blocked,omitempty" desc:"Blocked says why it can't be overridden (\"\" when it can): installing\nthe template again is the way then."`
	With             []string `json:"with,omitempty" desc:"With are the IDs of the installs overridden with it: everything its\ntemplate brings that came from its template too, and whose template\nchanged. WithEdited are those of them I edited."`
	WithEdited       []string `json:"withEdited,omitempty"`
	Adds             []string `json:"adds,omitempty" desc:"Adds are what its new version needs that isn't there, as With names\nthem: installed with it from their templates, not trusted."`

	of    templates.Template
	rec   installs.Record
	takes []fromTemplate
}

type Overridden struct {
	ID      string `json:"id" desc:"ID is what it is and its name, as in TemplateUpdate."`
	Name    string `json:"name"`
	Kind    string `json:"kind" jsonschema:"enum=routine,enum=program,enum=hook,enum=stream,enum=app,enum=plugin,enum=dataset"`
	Version string `json:"version,omitempty"`
	Trusted bool   `json:"trusted" desc:"Trusted is whether it's trusted now: kept when it was before."`
	Added   bool   `json:"added,omitempty" desc:"Added is true when it wasn't there: the new version of another needs it."`
}

type installRecorded struct {
	ID     string
	Record installs.Record
}

func (c *installRecorded) apply(g *graph) error {
	o, err := g.installedAs(c.ID)
	if err != nil {
		return err
	}
	o.installed().template.Store(&c.Record)
	return nil
}

func (g *graph) installedAs(id string) (needsTrust, error) {
	if o, ok := g.exists.At(id).(needsTrust); ok && hasFile(o) {
		return o, nil
	}
	return nil, fmt.Errorf("no %s is installed", calledByKey(id))
}

type updatesSkipped struct {
	Hashes map[string]string
	Was    map[string]installs.Record
}

func (c *updatesSkipped) apply(g *graph) error {
	var errs []error
	for id, hash := range c.Hashes {
		o, err := g.installedAs(id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rec := c.Was[id]
		if now := o.installed().template.Load(); now != nil {
			rec = *now
		}
		rec.Skipped = hash
		o.installed().template.Store(&rec)
	}
	return errors.Join(errs...)
}

func (a *App) installedHash(id string) (string, error) {
	o, err := a.graph.installedAs(id)
	if err != nil {
		return "", err
	}
	if x := o.defined(); x != nil {
		return contentsOf(x), nil
	}
	if u := o.fromFile().unloaded.Load(); u != nil {
		return u.contents, nil
	}
	return "", o.fromFile().notLoading(false).Err()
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

func (a *App) installRecords(list []templates.Template) map[string]installs.Record {
	recs := map[string]installs.Record{}
	for o := range all[needsTrust](a.graph) {
		if !hasFile(o) {
			continue
		}
		if rec := o.installed().template.Load(); rec != nil {
			recs[o.Key()] = *rec
		} else if x := o.defined(); x != nil {
			if rec, ok := match(a.Layout, o, x, list); ok {
				recs[o.Key()] = rec
			}
		}
	}
	return recs
}

func match(l Layout, o needsTrust, x Installation, list []templates.Template) (installs.Record, bool) {
	same := slices.DeleteFunc(slices.Clone(list), func(t templates.Template) bool { return t.Name != o.Name() || formStore(t) != x.Store() })
	if len(same) == 0 {
		return installs.Record{}, false
	}
	cur := contentsOf(x)
	for _, t := range same {
		if alike, err := sameAsTemplate(l, t, x, cur); err == nil && alike {
			return installs.Record{Template: t.ID, Version: t.Version, Hash: t.Hash, Installed: cur, Matched: true}, true
		}
	}
	if !o.kind().installedBeforeRecords() {
		return installs.Record{}, false
	}
	if n, ok := o.(configurable); ok && len(same) > 1 && !same[0].Folder() {
		same = slices.DeleteFunc(slices.Clone(same), func(t templates.Template) bool { return !paramsAreOf(t, n, x) })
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

func sameAsTemplate(l Layout, t templates.Template, x Installation, cur string) (bool, error) {
	if !t.Folder() {
		return cur == t.Hash || withoutVersion(x.Source()) == withoutVersion(t.Source), nil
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
	raw, err := os.ReadFile(desc)
	if err != nil {
		return false, err
	}
	parsed, err := formStore(t).parse(x.Name(), desc, raw)
	if err != nil {
		return false, err
	}
	is, err := parsed.placed(l, filepath.Dir(desc))
	return err == nil && contentsOf(is) == cur, err
}

func withoutVersion(src string) string {
	lines := strings.Split(src, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool {
		return strings.HasPrefix(l, prompts.Namespace+".version:") || strings.HasPrefix(l, prompts.Namespace+".changes:")
	}), "\n")
}

func chosenParams(n configurable) map[string]string {
	params := map[string]string{}
	for key, v := range n.chosen() {
		if param, is := strings.CutPrefix(key, paramSetting); is {
			params[param] = v
		}
	}
	return params
}

func paramsAreOf(t templates.Template, n configurable, x Installation) bool {
	have, chosen := 0, chosenParams(n)
	vals, _ := n.valuesOf(x)
	for _, s := range vals.States() {
		if _, field, _ := automations.KeyOf(s.Key); strings.HasPrefix(field, paramSetting) && !s.IsDefault {
			have++
		}
	}
	return have == len(t.Params) && !slices.ContainsFunc(t.Params, func(p prompts.Param) bool { return !takes(p, chosen) })
}

type templateUpdatesAsked struct{ All bool }

func (c *Client) TemplateUpdates(ctx context.Context, all bool) ([]TemplateUpdate, error) {
	return requested[[]TemplateUpdate](ctx, c, &templateUpdatesAsked{all}, io.Discard)
}

func (q *templateUpdatesAsked) answer(_ context.Context, g *graph) (any, error) {
	return g.app.templateUpdates(q.All)
}

func (a *App) templateUpdates(all bool) ([]TemplateUpdate, error) {
	list, err := shipped()
	if err != nil {
		return nil, err
	}
	recs, byID := a.installRecords(list), map[string]TemplateUpdate{}
	for id, rec := range recs {
		o, err := a.graph.installedAs(id)
		if err != nil {
			continue
		}
		t, err := findShipped(list, rec.Template)
		if err != nil || t.Hash == rec.Hash || t.Form.(Store) != o.kind() {
			continue
		}
		u := TemplateUpdate{ID: id, Name: o.Name(), Kind: t.Kind, Template: t.ID, InstalledVersion: rec.Version, Version: t.Version,
			Changes: t.Changes, Edited: EditedUnknown, Skipped: rec.Skipped == t.Hash, of: t, rec: rec}
		if rec.Installed != "" {
			u.Edited = EditedNo
			if cur, err := a.installedHash(id); err != nil || cur != rec.Installed {
				u.Edited = EditedYes
			}
		}
		u.Blocked = a.blockedByBackend(t)
		byID[id] = u
	}
	out := []TemplateUpdate{}
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		if u := byID[id]; all || !u.Skipped {
			a.updatesWith(&u, list, recs, byID)
			out = append(out, u)
		}
	}
	slices.SortStableFunc(out, func(x, y TemplateUpdate) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

func (a *App) updatesWith(u *TemplateUpdate, list []templates.Template, recs map[string]installs.Record, byID map[string]TemplateUpdate) {
	below, err := u.of.Brought(list, func(form templates.Form, name string) bool {
		_, err := findShipped(list, recs[form.(Store).key(name)].Template)
		return a.hasInstalled(form, name) && err != nil
	})
	if err != nil {
		u.Blocked = cmp.Or(u.Blocked, err.Error())
	}
	known := a.valuesAt(u.ID, u.rec)
	for _, w := range below {
		id := formStore(w).key(w.Name)
		for param, v := range a.valuesAt(id, recs[id]) {
			if _, have := known[param]; !have {
				known[param] = v
			}
		}
	}
	for _, w := range below {
		id := formStore(w).key(w.Name)
		is, changed := byID[id]
		switch {
		case changed:
			u.With = append(u.With, id)
			if is.Edited != EditedNo {
				u.WithEdited = append(u.WithEdited, id)
			}
			if why := a.takesUpdate(u, is, known); why != "" {
				u.Blocked = cmp.Or(u.Blocked, calledByKey(id)+": "+why)
			}
		case !a.hasInstalled(w.Form, w.Name):
			u.Adds, u.takes = append(u.Adds, id), append(u.takes, fromTemplate{Template: w, as: w.Name, values: fitting(w.Params, known)})
			if why := cmp.Or(a.blockedByBackend(w), needsValues(w, known)); why != "" {
				u.Blocked = cmp.Or(u.Blocked, calledByKey(id)+", which it needs now: "+why)
			}
		}
	}
	u.Blocked = cmp.Or(u.Blocked, a.takesUpdate(u, *u, known))
}

func (a *App) takesUpdate(u *TemplateUpdate, is TemplateUpdate, known map[string]string) (blocked string) {
	values := fitting(is.of.Params, a.valuesAt(is.ID, is.rec))
	for _, p := range is.of.Params {
		if _, have := values[p.Name]; !have && p.Required && takes(p, known) {
			values[p.Name] = known[p.Name]
		}
	}
	u.takes = append(u.takes, fromTemplate{Template: is.of, as: is.Name, values: values, replaces: &is.rec})
	return cmp.Or(is.Blocked, needsValues(is.of, values))
}

func (a *App) blockedByBackend(t templates.Template) string {
	backend, err := a.Backend()
	switch {
	case err != nil:
		return err.Error()
	case !t.Supports(backend.Name()):
		return fmt.Sprintf("the new version works only with the %s backend", strings.Join(t.Backends, " or "))
	}
	return ""
}

func (a *App) valuesAt(id string, rec installs.Record) map[string]string {
	values := maps.Clone(rec.Values)
	if values == nil {
		values = map[string]string{}
	}
	if o, err := a.graph.installedAs(id); err == nil {
		if n, ok := o.(configurable); ok {
			maps.Copy(values, chosenParams(n))
		}
	}
	return values
}

func takes(p prompts.Param, values map[string]string) bool {
	v, ok := values[p.Name]
	_, err := p.Setting("").Parse(v)
	return ok && err == nil
}

func fitting(params []prompts.Param, values map[string]string) map[string]string {
	fit := map[string]string{}
	for _, p := range params {
		if takes(p, values) {
			fit[p.Name] = values[p.Name]
		}
	}
	return fit
}

func needsValues(t templates.Template, values map[string]string) string {
	var missing []string
	for _, p := range t.Params {
		if p.Required && !takes(p, values) {
			missing = append(missing, p.Name)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return "the new version needs a value for " + strings.Join(missing, ", ") + ": install it again"
}

func updatesNamed(ups []TemplateUpdate, names []string) ([]TemplateUpdate, error) {
	var out []TemplateUpdate
	for _, n := range names {
		var are []TemplateUpdate
		var ids []string
		for _, u := range ups {
			if u.ID == n || u.Name == n {
				are, ids = append(are, u), append(ids, u.ID)
			}
		}
		switch len(are) {
		case 0:
			return nil, fmt.Errorf("%s has no template update", n)
		case 1:
			out = append(out, are[0])
		default:
			return nil, fmt.Errorf("%s is the name of more than one: say which (%s)", n, strings.Join(ids, " or "))
		}
	}
	return out, nil
}

type templatesSkipAct struct{ Names []string }

func (c *Client) SkipTemplateUpdates(names []string) (skipped []string, err error) {
	return requested[[]string](context.Background(), c, &templatesSkipAct{names}, io.Discard)
}

func (a *App) skipTemplateUpdates(names []string) ([]string, error) {
	ups, err := a.templateUpdates(true)
	if err != nil {
		return nil, err
	}
	named, err := updatesNamed(ups, names)
	if err != nil {
		return nil, err
	}
	return a.skips(named)
}

func (a *App) skips(ups []TemplateUpdate) ([]string, error) {
	skipped := []string{}
	if len(ups) == 0 {
		return skipped, nil
	}
	c := &updatesSkipped{Hashes: map[string]string{}, Was: map[string]installs.Record{}}
	for _, u := range ups {
		c.Hashes[u.ID], c.Was[u.ID] = u.of.Hash, u.rec
		skipped = append(skipped, u.ID)
	}
	return skipped, a.change(c)
}

func findShipped(list []templates.Template, id string) (templates.Template, error) {
	for _, t := range list {
		if t.ID == id {
			return t, nil
		}
	}
	return templates.Template{}, fmt.Errorf("no template %s", id)
}

type OverrideAsked struct {
	Names         []string
	All, SkipRest bool
}

type OverrideDone struct {
	Overridden []Overridden
	Skipped    []string
}

type templatesOverrideAct OverrideAsked

func (c *Client) OverrideFromTemplates(ctx context.Context, q OverrideAsked, log io.Writer) (OverrideDone, error) {
	return requested[OverrideDone](ctx, c, (*templatesOverrideAct)(&q), log)
}

func (a *App) overrideFromTemplates(ctx context.Context, q OverrideAsked, log io.Writer) (OverrideDone, error) {
	done := OverrideDone{Overridden: []Overridden{}}
	ups, err := a.templateUpdates(true)
	if err != nil {
		return done, err
	}
	offered := slices.DeleteFunc(slices.Clone(ups), func(u TemplateUpdate) bool { return u.Skipped || u.Blocked != "" })
	named := offered
	if !q.All {
		if named, err = updatesNamed(ups, q.Names); err != nil {
			return done, err
		}
	}
	var all []fromTemplate
	for _, u := range named {
		if u.Blocked != "" {
			return done, fmt.Errorf("%s: %s", u.Name, u.Blocked)
		}
		for _, t := range u.takes {
			if !slices.ContainsFunc(all, func(o fromTemplate) bool { return o.id() == t.id() }) {
				all = append(all, t)
			}
		}
	}
	if len(all) == 0 {
		return done, nil
	}
	taken, err := a.takeFromTemplates(ctx, all, log)
	if err != nil {
		return done, err
	}
	for _, t := range all {
		_, trusted := taken.Approvals[t.id()]
		done.Overridden = append(done.Overridden, Overridden{ID: t.id(), Name: t.as, Kind: t.Kind, Version: t.Version, Trusted: trusted, Added: t.replaces == nil})
	}
	if q.SkipRest {
		rest := slices.DeleteFunc(offered, func(u TemplateUpdate) bool { _, did := taken.Records[u.ID]; return did })
		if done.Skipped, err = a.skips(rest); err != nil {
			return done, fmt.Errorf("all of it is updated, but the rest couldn't be left as it is: %w", err)
		}
	}
	return done, nil
}

func (a *App) trustNow(id string) error {
	o, err := a.graph.installedAs(id)
	if err != nil {
		return err
	}
	return a.trustWith(map[string]trust.Approval{id: reviewOf(o).Approval})
}

func shippedAs(o needsTrust, x Installation) (*installs.Record, error) {
	if product.TemplatesDir == "" {
		return nil, nil
	}
	list, err := shipped()
	if rec, ok := match(o.fromFile().g.app.Layout, o, x, list); ok {
		return &rec, nil
	}
	return nil, err
}
