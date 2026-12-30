package ui

import (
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
	async   Async
	aside   Async
	resized func()
	confirm func(title, message, action string, yes func())

	view     *fyne.Container
	list     []contract.OptionalPage
	doing    map[string]string
	problems map[string]string
}

func newOptionalPages(c cli.CLI, win fyne.Window, async, aside Async, resized func()) *optionalPages {
	return &optionalPages{cli: c, async: async, aside: aside, resized: resized, confirm: confirmDialog(win), view: container.NewVBox(),
		doing: map[string]string{}, problems: map[string]string{}}
}

func (o *optionalPages) read() {
	o.async(func() func() {
		list, err := o.cli.PagesList()
		return func() {
			if err == nil {
				o.list = list
			}
			o.draw()
		}
	})
}

func (o *optionalPages) install(p contract.OptionalPage) {
	o.change(p.ID, "Installing…", func(c cli.CLI) error { _, err := c.PagesInstall(p.ID); return err })
}

func (o *optionalPages) uninstall(p contract.OptionalPage) {
	o.confirm("Uninstall "+p.Title+"?", "Its page and its automations are removed, with their settings. What they saved and their run history are kept.", "Uninstall", func() {
		o.change(p.ID, "Uninstalling…", func(c cli.CLI) error { _, err := c.PagesUninstall(p.ID); return err })
	})
}

func (o *optionalPages) change(id, doing string, change func(cli.CLI) error) {
	o.doing[id] = doing
	delete(o.problems, id)
	o.draw()
	o.aside(func() func() {
		err := change(o.cli.Within(pageInstallWait))
		return func() {
			delete(o.doing, id)
			if err != nil {
				o.problems[id] = err.Error()
			}
			o.read()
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
	if problem := o.problems[p.ID]; problem != "" {
		left.Add(errorRow(problem))
	}
	button := widget.NewButton("Install", func() { o.install(p) })
	if p.Installed {
		button = widget.NewButton("Uninstall…", func() { o.uninstall(p) })
	}
	if doing := o.doing[p.ID]; doing != "" {
		button.SetText(doing)
		button.Disable()
	}
	return padded(6, 6, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, container.NewCenter(button), left))
}
