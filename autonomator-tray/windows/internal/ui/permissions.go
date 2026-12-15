package ui

import (
	"net/url"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var PermissionPollEvery = 3 * time.Second

type granter struct {
	cli     cli.CLI
	async   Async
	redraw  func()
	asked   func()
	openURL func(string) error

	granting string
	notes    map[string]string
	errors   map[string]string
	waiting  map[string]bool
}

var Focus = func() {}

func newGranter(c cli.CLI, async Async, redraw, asked func()) *granter {
	return &granter{cli: c, async: async, redraw: redraw, asked: asked, openURL: openURL,
		notes: map[string]string{}, errors: map[string]string{}, waiting: map[string]bool{}}
}

func openURL(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	if app := fyne.CurrentApp(); app != nil {
		return app.OpenURL(u)
	}
	return nil
}

func (g *granter) grant(permission string) {
	g.granting = permission
	delete(g.errors, permission)
	g.redraw()
	g.async(func() func() {
		r, err := g.cli.PermissionsRequest(permission)
		return func() {
			g.granting = ""
			if err != nil {
				g.errors[permission] = err.Error()
			} else {
				g.notes[permission] = r.Instructions
				if r.State == "granted" {
					delete(g.waiting, permission)
					Focus()
				} else {
					g.waiting[permission] = true
				}
				if r.State != "granted" && !r.Asked && r.SettingsURL != "" {
					if err := g.openURL(r.SettingsURL); err != nil {
						g.errors[permission] = err.Error()
					}
				}
			}
			g.redraw()
			g.asked()
		}
	})
}

func permissions(rows []contract.DependencyRow, keep func(contract.PermissionView) bool) []contract.DependencyRow {
	var out []contract.DependencyRow
	for _, r := range rows {
		if r.Permission != nil && keep(*r.Permission) {
			out = append(out, r)
		}
	}
	return out
}

func blocks(p contract.PermissionView) bool { return p.Blocks }

func listed(p contract.PermissionView) bool { return p.Shown }

func blocked(rows []contract.DependencyRow) bool { return len(permissions(rows, blocks)) > 0 }

func (g *granter) saw(rows []contract.DependencyRow) {
	for _, r := range rows {
		if p := r.Permission; p != nil && p.State == "granted" && g.waiting[p.Permission] {
			delete(g.waiting, p.Permission)
			delete(g.notes, p.Permission)
			Focus()
		}
	}
}

func (g *granter) rows(rows []contract.DependencyRow) []fyne.CanvasObject {
	var out []fyne.CanvasObject
	for _, r := range rows {
		p := *r.Permission
		icon := widget.NewIcon(theme.NewSuccessThemedResource(theme.ConfirmIcon()))
		if p.Blocks {
			icon = widget.NewIcon(theme.NewWarningThemedResource(theme.WarningIcon()))
		}
		about := p.StateText
		if len(r.By) > 0 {
			about = "for " + strings.Join(r.By, " and ") + " · " + about
		}
		name := widget.NewLabelWithStyle(p.Label, fyne.TextAlignLeading, fyne.TextStyle{Bold: p.Blocks})
		var action fyne.CanvasObject = container.NewHBox()
		if p.Blocks {
			if g.granting == p.Permission {
				action = spinner()
			} else {
				perm := p.Permission
				b := widget.NewButton("Grant…", func() { g.grant(perm) })
				if g.granting != "" {
					b.Disable()
				}
				action = container.NewCenter(b)
			}
		}
		row := container.NewVBox(container.NewBorder(nil, nil, container.NewCenter(icon), action,
			container.NewVBox(name, padded(-10, 0, 0, 0, quiet(about)))))
		if note := g.notes[p.Permission]; note != "" && p.Blocks {
			row.Add(text(note))
		}
		if e := g.errors[p.Permission]; e != "" {
			row.Add(errorRow(e))
		}
		out = append(out, padded(2, 2, rowInset-8, rowInset-8, row))
	}
	return out
}

func (g *granter) banner(name, wontRun string, rows []contract.DependencyRow) fyne.CanvasObject {
	blocking := permissions(rows, blocks)
	if len(blocking) == 0 {
		return nil
	}
	title := name + " needs a permission"
	if len(blocking) > 1 {
		title = name + " needs permissions"
	}
	objects := []fyne.CanvasObject{cardTitle(title), padded(0, 0, rowInset-8, rowInset-8, secondary(wontRun))}
	return card(false, append(objects, g.rows(blocking)...)...)
}

func (g *granter) card(rows []contract.DependencyRow) fyne.CanvasObject {
	list := permissions(rows, listed)
	if len(list) == 0 {
		return nil
	}
	objects := []fyne.CanvasObject{cardTitle("Permissions"), divider()}
	objects = append(objects, g.rows(list)...)
	return card(false, append(objects, padded(0, 6, 0, 0, container.NewHBox()))...)
}

func pollPermissions(async Async, waiting func() bool, load func()) {
	if PermissionPollEvery <= 0 {
		return
	}
	async(func() func() {
		time.Sleep(PermissionPollEvery)
		return func() {
			if waiting() {
				load()
				pollPermissions(async, waiting, load)
			}
		}
	})
}
