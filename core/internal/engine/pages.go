package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

func PagesShown(l Layout) []product.Page {
	return product.PagesShown(readConfigOrDefaults(l).Bool)
}

func readConfigOrDefaults(l Layout) settings.Values {
	is, _ := readConfig(l.Config())
	return is.values
}

type PageChanged struct {
	ID      string   `json:"id"`
	Added   []string `json:"added,omitempty" desc:"Added is what installing it added, each its kind and name. All of it is\noff and not trusted."`
	Removed []string `json:"removed,omitempty" desc:"Removed is what uninstalling it removed."`
	Kept    []string `json:"kept,omitempty" desc:"Kept is what was left as it is: on installing, what was there already;\non uninstalling, what something else uses."`
}

type pageInstallAct struct{ ID string }

type pageUninstallAct struct{ ID string }

func (c *Client) InstallPage(ctx context.Context, id string, log io.Writer) (PageChanged, error) {
	return requested[PageChanged](ctx, c, &pageInstallAct{id}, log)
}

func (c *Client) UninstallPage(ctx context.Context, id string) (PageChanged, error) {
	return requested[PageChanged](ctx, c, &pageUninstallAct{id}, io.Discard)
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

func (a *App) installPageHere(ctx context.Context, id string, log io.Writer) (PageChanged, error) {
	p, err := optionalPage(id)
	if err != nil {
		return PageChanged{}, err
	}
	done := PageChanged{ID: id}
	all, err := a.templatesOf(p)
	if err != nil {
		return done, err
	}
	for _, t := range all {
		called := t.Kind + " " + t.Name
		if a.hasInstalled(t.Form, t.Name) {
			done.Kept = append(done.Kept, called)
			continue
		}
		if _, err := a.installTemplateNamed(ctx, templateInstallAct{ID: t.ID}, log); err != nil {
			return done, fmt.Errorf("%s isn't installed: %w", p.Title, err)
		}
		done.Added = append(done.Added, called)
	}
	_, err = a.changeSettingHere(ctx, &settingChanged{Key: p.Setting(), Value: "true"})
	return done, err
}

func (a *App) uninstallPageHere(ctx context.Context, id string) (PageChanged, error) {
	p, err := optionalPage(id)
	if err != nil {
		return PageChanged{}, err
	}
	done := PageChanged{ID: id}
	all, err := a.templatesOf(p)
	if err != nil {
		return done, err
	}
	records := a.installRecords(all)
	ours := map[string]bool{}
	for _, t := range all {
		key := formStore(t).key(t.Name)
		ours[key] = a.hasInstalled(t.Form, t.Name) && records[key].Template == t.ID
	}
	used := map[string][]string{}
	for x := range installed[needsTrust](a.graph) {
		for _, e := range edgesOf(x) {
			if to := e.to.Key(); ours[to] && !ours[x.Key()] {
				used[to] = append(used[to], calledByKey(x.Key()))
			}
		}
	}
	for _, t := range all {
		key := formStore(t).key(t.Name)
		if _, automation := a.graph.at(formStore(t), t.Name).(*automation); automation && len(used[key]) > 0 {
			slices.Sort(used[key])
			return done, fmt.Errorf("%s can't be uninstalled while the %s relies on its %s: change that first", p.Title, strings.Join(used[key], " and the "), t.Name)
		}
	}
	slices.Reverse(all)
	for _, t := range all {
		s := formStore(t)
		key, called := s.key(t.Name), t.Kind+" "+t.Name
		if !ours[key] {
			continue
		}
		if len(used[key]) > 0 {
			done.Kept = append(done.Kept, called)
			for _, below := range t.With {
				for _, b := range all {
					if b.ID == below {
						used[formStore(b).key(b.Name)] = append(used[formStore(b).key(b.Name)], called)
					}
				}
			}
			continue
		}
		if _, err := a.deleteHere(ctx, deleteAct{Store: s.Name(), Name: t.Name}); err != nil {
			return done, fmt.Errorf("%s isn't all uninstalled: %w", p.Title, err)
		}
		done.Removed = append(done.Removed, called)
	}
	_, err = a.changeSettingHere(ctx, &settingChanged{Key: p.Setting(), Reset: true})
	return done, err
}

func (a *App) templatesOf(p product.Page) (out []templates.Template, err error) {
	dir, err := product.Templates()
	if err != nil {
		return nil, err
	}
	list, err := listTemplates(dir)
	if err != nil {
		return nil, err
	}
	for _, id := range p.Templates {
		i := slices.IndexFunc(list, func(t templates.Template) bool { return t.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("the page %s works with the template %s, which isn't there", p.ID, id)
		}
		with, err := list[i].Brought(list, nil)
		if err != nil {
			return nil, err
		}
		for _, t := range append(with, list[i]) {
			if !slices.ContainsFunc(out, func(o templates.Template) bool { return o.ID == t.ID }) {
				out = append(out, t)
			}
		}
	}
	return out, nil
}
