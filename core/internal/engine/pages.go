package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

func PagesShown(l Layout) []product.Page {
	is, _ := readConfig(l.Config())
	return product.PagesShown(is.values.List(settings.InstalledPages))
}

type PageFacts struct {
	product.Page
	Installed bool            `json:"installed"`
	Missing   []string        `json:"missing,omitempty"`
	Kept      []KeptInstalled `json:"kept,omitempty"`
	Blocked   said.Text       `json:"blocked,omitzero"`
	Copies    []KeptInstalled `json:"copiesMade,omitempty"`
}

type pagesListed struct{}

func (c *Client) OptionalPages(ctx context.Context) ([]PageFacts, error) {
	return requested[[]PageFacts](ctx, c, &pagesListed{}, io.Discard)
}

func (*pagesListed) answer(_ context.Context, g *graph) (any, error) {
	installed, err := g.config().read().installedPages()
	if err != nil {
		return nil, err
	}
	out := []PageFacts{}
	for _, p := range product.Pages {
		if !p.Optional() {
			continue
		}
		plan, err := g.app.planPage(p)
		if err != nil {
			return nil, err
		}
		is := PageFacts{Page: p, Installed: slices.Contains(installed, p.ID), Kept: plan.kept, Copies: g.app.copiesOf(p)}
		for _, t := range plan.adds {
			is.Missing = append(is.Missing, calledByKey(t.id()))
		}
		if plan.blocked != nil {
			is.Blocked = said.TextOf(plan.blocked)
		}
		out = append(out, is)
	}
	return out, nil
}

type PageChanged struct {
	ID      string             `json:"id"`
	Added   []string           `json:"added,omitempty" desc:"Added is what installing it added, each its kind and name. All of it is\ntrusted and on."`
	Trusted []string           `json:"trusted,omitempty" desc:"Trusted is what was there already, not trusted, and is trusted and on now."`
	Paused  []string           `json:"paused,omitempty" desc:"Paused is what was there already, no longer trusted, and is trusted now, but\nstays off as I had paused it."`
	Removed []string           `json:"removed,omitempty" desc:"Removed is what uninstalling it removed."`
	Kept    []KeptInstalled    `json:"kept,omitempty" desc:"Kept is what was left as it is: on installing, what was there already;\non uninstalling, what I installed myself, or something else needs."`
	Unmet   []runstatus.Reason `json:"unmet,omitempty" desc:"Unmet is what still keeps its automations from running, each with its fix."`
}

type pageInstallAct struct{ ID, Shown string }

type pageUninstallAct struct {
	ID     string
	Copies []string
}

func (c *Client) InstallPage(ctx context.Context, id, shown string, log io.Writer) (PageChanged, error) {
	return requested[PageChanged](ctx, c, &pageInstallAct{id, shown}, log)
}

func (c *Client) UninstallPage(ctx context.Context, id string, copies []string) (PageChanged, error) {
	return requested[PageChanged](ctx, c, &pageUninstallAct{id, copies}, io.Discard)
}

func optionalPage(id string) (product.Page, error) {
	i := slices.IndexFunc(product.Pages, func(p product.Page) bool { return p.ID == id })
	if i < 0 {
		return product.Page{}, fmt.Errorf("no page %q (see `%s pages list`)", id, product.Command)
	}
	if p := product.Pages[i]; p.Optional() {
		return p, nil
	}
	return product.Page{}, fmt.Errorf("the page %s is always there: it has nothing to install", id)
}

func (a *App) uninstallPageHere(ctx context.Context, id string, copies []string) (PageChanged, error) {
	p, err := optionalPage(id)
	if err != nil {
		return PageChanged{}, err
	}
	itsTurnEnds, err := a.waitsItsTurn(ctx)
	if err != nil {
		return PageChanged{}, err
	}
	defer itsTurnEnds()
	ctx = context.WithoutCancel(ctx)
	if err := os.RemoveAll(a.Layout.BuiltForReview(id)); err != nil {
		return PageChanged{}, err
	}
	_ = a.graph.settle(ctx)
	going, kept, err := a.whatGoesWith(p)
	if err == nil {
		err = allNamed(a.copiesOf(p), copies)
	}
	if err == nil {
		err = a.graph.canAllGo(going)
	}
	if err != nil {
		return PageChanged{}, fmt.Errorf("%s can't be uninstalled: %w", p.Title, err)
	}
	gone, err := a.deletes(ctx, going, func(g *graph) error { return g.canAllGo(going) })
	done := PageChanged{ID: id, Kept: kept}
	for _, o := range gone {
		done.Removed = append(done.Removed, calledByKey(o.Key()))
	}
	if err != nil {
		return done, fmt.Errorf("%s isn't uninstalled: %w", p.Title, err)
	}
	return done, a.isntListed(ctx, id)
}

func (a *App) isntListed(ctx context.Context, id string) error {
	if installed, err := a.graph.config().read().installedPages(); err != nil || !slices.Contains(installed, id) {
		return err
	}
	return a.writesTheConfig(ctx, a.listsPage(id, false))
}

func (a *App) listsPage(id string, is bool) (write func() error) {
	return func() error {
		st := settings.Store{Path: a.Layout.Config()}
		saved, err := st.Saved()
		if err != nil {
			return err
		}
		values, _ := settings.ValuesOf(settings.Registry, saved)
		installed := slices.DeleteFunc(slices.Clone(values.List(settings.InstalledPages)), func(other string) bool { return other == id })
		if is {
			installed = append(installed, id)
		}
		if len(installed) == 0 {
			return st.Reset(settings.InstalledPages)
		}
		return st.Set(settings.InstalledPages, strings.Join(installed, ","))
	}
}

type pagePlan struct {
	adds    []fromTemplate
	kept    []KeptInstalled
	blocked error
}

func (a *App) planPage(p product.Page) (plan pagePlan, err error) {
	dir, err := product.Templates()
	if err != nil {
		return plan, err
	}
	all, err := listTemplates(dir)
	if err != nil {
		return plan, err
	}
	records := a.installRecords(all)
	keep := func(k KeptInstalled) {
		if !slices.Contains(plan.kept, k) {
			plan.kept = append(plan.kept, k)
		}
	}
	thereAlready := func(form templates.Form, name string) (KeptInstalled, bool) {
		k, there := a.keptIfThere(form, name, all, records)
		from, recorded := records[k.id]
		k.Another = k.Another || recorded && from.Hash == ""
		return k, there
	}
	works, blocked := whatItWorksWith(p, all, func(form templates.Form, name string) bool {
		k, there := thereAlready(form, name)
		_, fromNone := findShipped(all, records[k.id].Template)
		if !there || !k.Another && fromNone == nil {
			return false
		}
		keep(k)
		return true
	})
	for _, t := range works {
		k, there := thereAlready(t.Form, t.Name)
		switch {
		case there && k.Another && slices.Contains(p.Templates, t.ID):
			blocked = cmp.Or(blocked, fmt.Errorf("the %s %s isn't the one it comes with: give yours another name, or delete it, first", k.Kind, k.Name))
		case !there:
			plan.adds = append(plan.adds, fromTemplate{Template: t, as: t.Name, page: p.ID, builtIn: a.Layout.BuiltForReview(p.ID)})
			blocked = cmp.Or(blocked, a.canInstall(t), asksForAValue(t))
			if why := a.graph.nameTaken(formStore(t), t.Name); !why.IsZero() {
				blocked = cmp.Or(blocked, error(&said.Error{Text: why}))
			}
		}
		if there {
			keep(k)
		}
	}
	plan.blocked = blocked
	return plan, nil
}

func whatItWorksWith(p product.Page, all []templates.Template, installed func(form templates.Form, name string) bool) (out []templates.Template, err error) {
	for _, id := range p.Templates {
		t, missing := findShipped(all, id)
		if missing != nil {
			err = errors.Join(err, missing)
			continue
		}
		with, wrong := t.Brought(all, installed)
		err = errors.Join(err, wrong)
		for _, t := range append(with, t) {
			if !slices.ContainsFunc(out, func(o templates.Template) bool { return o.ID == t.ID }) {
				out = append(out, t)
			}
		}
	}
	return out, err
}

func asksForAValue(t templates.Template) error {
	for _, param := range t.Params {
		if param.Required {
			return fmt.Errorf("%s needs a value for %s, and nothing asks for one when a page is installed: it needs a default", t.ID, param.Name)
		}
	}
	return nil
}

func CheckPages(pages []product.Page, dir string) error {
	all, err := listTemplates(dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, p := range pages {
		works, err := whatItWorksWith(p, all, nil)
		for _, t := range works {
			err = errors.Join(err, asksForAValue(t))
		}
		for _, id := range p.Copies {
			_, missing := findShipped(all, id)
			err = errors.Join(err, missing)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("page %q: %w", p.ID, err))
		}
	}
	return errors.Join(errs...)
}

func isCopyOf(p product.Page, o needsTrust) bool {
	rec := o.installed().template.Load()
	return rec != nil && slices.Contains(p.Copies, rec.Template)
}

func (a *App) copiesOf(p product.Page) (copies []KeptInstalled) {
	for o := range all[needsTrust](a.graph) {
		if hasFile(o) && isCopyOf(p, o) {
			copies = append(copies, keptAs(o))
		}
	}
	slices.SortFunc(copies, func(x, y KeptInstalled) int { return strings.Compare(x.id, y.id) })
	return copies
}

func allNamed(copies []KeptInstalled, named []string) error {
	var names, unnamed []string
	for _, c := range copies {
		names = append(names, c.Name)
		if !slices.Contains(named, c.Name) {
			unnamed = append(unnamed, c.Kind+" "+c.Name)
		}
	}
	if len(unnamed) == 0 {
		return nil
	}
	return fmt.Errorf("that also removes the %s, made from its templates. Uninstall it again to go ahead (in a terminal, with --copies %s)", strings.Join(unnamed, ", the "), strings.Join(names, ","))
}

func (a *App) whatGoesWith(p product.Page) (going []definedByFile, kept []KeptInstalled, err error) {
	shown, err := a.graph.config().read().installedPages()
	if err != nil {
		return nil, nil, err
	}
	its, err := a.planPage(p)
	if err != nil {
		return nil, nil, err
	}
	var others []KeptInstalled
	for _, q := range product.Pages {
		if q.ID == p.ID || !slices.Contains(shown, q.ID) {
			continue
		}
		plan, err := a.planPage(q)
		if err != nil {
			return nil, nil, err
		}
		others = append(others, plan.kept...)
	}
	among := func(list []KeptInstalled, o needsTrust) bool {
		return slices.ContainsFunc(list, func(k KeptInstalled) bool { return k.id == o.Key() })
	}
	for o := range all[needsTrust](a.graph) {
		page, copied := o.installed().addedByPage(), isCopyOf(p, o)
		switch {
		case !hasFile(o) || page != p.ID && !copied && !among(its.kept, o):
		case page == "" && !copied || among(others, o):
			kept = append(kept, keptAs(o))
		default:
			going = append(going, o)
		}
	}
	slices.SortFunc(going, func(x, y definedByFile) int { return strings.Compare(x.Key(), y.Key()) })
	for {
		used := slices.IndexFunc(going, func(o definedByFile) bool { return len(a.graph.usersOf(o, going)) > 0 })
		if used < 0 {
			slices.SortFunc(kept, func(x, y KeptInstalled) int { return strings.Compare(x.id, y.id) })
			return going, kept, nil
		}
		o := going[used].(needsTrust)
		if _, automation := o.(*automation); automation {
			return nil, nil, usedBy(o, a.graph.usersOf(o, going))
		}
		kept, going = append(kept, keptAs(o)), slices.Delete(going, used, used+1)
	}
}
