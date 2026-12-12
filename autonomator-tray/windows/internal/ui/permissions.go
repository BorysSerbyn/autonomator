package ui

import (
	"net/url"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var AppName = ""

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
		r, err := g.cli.RequestPermission(permission)
		return func() {
			g.granting = ""
			if err != nil {
				g.errors[permission] = err.Error()
			} else {
				g.notes[permission] = cli.Instructions(r, AppName)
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

func (g *granter) saw(list []contract.PermissionView) {
	for _, p := range list {
		if p.State == "granted" && g.waiting[p.Permission] {
			delete(g.waiting, p.Permission)
			delete(g.notes, p.Permission)
			Focus()
		}
	}
}

func (g *granter) rows(list []contract.PermissionView) []fyne.CanvasObject {
	var out []fyne.CanvasObject
	for _, p := range list {
		icon := widget.NewIcon(theme.NewSuccessThemedResource(theme.ConfirmIcon()))
		if cli.Blocking(p) {
			icon = widget.NewIcon(theme.NewWarningThemedResource(theme.WarningIcon()))
		}
		about := cli.StateText(p)
		if r := cli.Reason(p); r != "" {
			about = r + " · " + about
		}
		name := widget.NewLabelWithStyle(p.Label, fyne.TextAlignLeading, fyne.TextStyle{Bold: cli.Blocking(p)})
		var action fyne.CanvasObject = container.NewHBox()
		if cli.Blocking(p) {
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
		if note := g.notes[p.Permission]; note != "" && cli.Blocking(p) {
			row.Add(text(note))
		}
		if e := g.errors[p.Permission]; e != "" {
			row.Add(errorRow(e))
		}
		out = append(out, padded(2, 2, rowInset-8, rowInset-8, row))
	}
	return out
}

func (g *granter) banner(name string, list []contract.PermissionView) fyne.CanvasObject {
	blocking := cli.BlockingPermissions(list)
	if len(blocking) == 0 {
		return nil
	}
	title := name + " needs a permission"
	if len(blocking) > 1 {
		title = name + " needs permissions"
	}
	objects := []fyne.CanvasObject{cardTitle(title), padded(0, 0, rowInset-8, rowInset-8, secondary(cli.WontRunText(list)))}
	return card(false, append(objects, g.rows(blocking)...)...)
}

func (g *granter) card(list []contract.PermissionView) fyne.CanvasObject {
	var shown []contract.PermissionView
	for _, p := range list {
		if cli.Shown(p) {
			shown = append(shown, p)
		}
	}
	if len(shown) == 0 {
		return nil
	}
	objects := []fyne.CanvasObject{cardTitle("Permissions"), divider()}
	objects = append(objects, g.rows(shown)...)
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
