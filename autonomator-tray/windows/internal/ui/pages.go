package ui

import (
	"slices"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const pageInstallWait = 10 * time.Minute

type optionalPages struct {
	cli     cli.CLI
	win     fyne.Window
	async   Async
	aside   Async
	resized func()
	confirm func(title, message, action string, yes func())

	view     *fyne.Container
	list     []contract.OptionalPage
	installs map[string]*turnOn
	doing    map[string]string
	problems map[string]string
}

func newOptionalPages(c cli.CLI, win fyne.Window, async, aside Async, resized func()) *optionalPages {
	return &optionalPages{cli: c.Within(pageInstallWait), win: win, async: async, aside: aside, resized: resized, confirm: confirmDialog(win), view: container.NewVBox(),
		installs: map[string]*turnOn{}, doing: map[string]string{}, problems: map[string]string{}}
}

func (o *optionalPages) read(then func()) {
	o.async(func() func() {
		list, err := o.cli.PagesList()
		return func() {
			if err == nil {
				o.list = list
			}
			then()
			o.draw()
		}
	})
}

func (o *optionalPages) install(p contract.OptionalPage) *turnOn {
	if o.installs[p.ID] == nil {
		actions := func() []contract.Action {
			i := slices.IndexFunc(o.list, func(q contract.OptionalPage) bool { return q.ID == p.ID })
			if i < 0 {
				return nil
			}
			return o.list[i].Actions
		}
		t := newTurnOn(o.cli, o.aside, o.win, p.Title, newPendingAction(o.aside, o.draw), actions, reviewOf(o.cli, actions, pageReviewed), o.read)
		t.verb = installs
		o.installs[p.ID] = t
	}
	return o.installs[p.ID]
}

func (o *optionalPages) uninstall(p contract.OptionalPage) {
	o.confirm("Uninstall "+p.Title+"?", "Its page and the automations added with it are removed, with their settings and any changes you made to them. What they saved and their run history are kept.", "Uninstall", func() {
		o.change(p.ID, "Uninstalling…", func() error { _, err := o.cli.PagesUninstall(p.ID); return err })
	})
}

func (o *optionalPages) change(id, doing string, change func() error) {
	o.doing[id] = doing
	delete(o.problems, id)
	o.draw()
	o.aside(func() func() {
		err := change()
		return func() {
			delete(o.doing, id)
			if err != nil {
				o.problems[id] = err.Error()
			}
			o.read(func() {})
		}
	})
}

func (o *optionalPages) draw() {
	o.view.Objects = nil
	for _, p := range o.list {
		o.view.Add(card(false, o.row(p)))
	}
	o.view.Refresh()
	o.resized()
}

func (o *optionalPages) row(p contract.OptionalPage) fyne.CanvasObject {
	left := lines(widget.NewLabel(p.Title))
	if p.Description != "" {
		left.Add(secondary(p.Description))
	}
	if p.Note != "" {
		left.Add(secondary(p.Note))
	}
	if problem := o.problems[p.ID]; problem != "" {
		left.Add(errorRow(problem))
	}
	return padded(6, 6, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, container.NewCenter(container.NewHBox(o.buttons(p)...)), left))
}

func (o *optionalPages) buttons(p contract.OptionalPage) []fyne.CanvasObject {
	install, doing := o.install(p), o.doing[p.ID]
	if install.working() {
		doing = install.busyText()
	}
	if doing != "" {
		button := widget.NewButton(doing, nil)
		button.Disable()
		return []fyne.CanvasObject{button}
	}
	var buttons []fyne.CanvasObject
	if a, offered := cli.Find(p.Actions, installs); offered {
		buttons = append(buttons, widget.NewButton(a.Label, install.start))
	} else if !p.Installed {
		blocked := widget.NewButton("Install…", nil)
		blocked.Disable()
		buttons = append(buttons, blocked)
	}
	if p.Installed {
		buttons = append(buttons, widget.NewButton("Uninstall…", func() { o.uninstall(p) }))
	}
	return buttons
}
