package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const addRemoteWidth = 520

type addRemote struct {
	cli   cli.CLI
	win   fyne.Window
	async Async

	name, destination, command *widget.Entry

	connecting bool
	problem    string
	added      *contract.RemoteAdded

	body           *fyne.Container
	dialog         *dialog.CustomDialog
	cancelB, doneB *widget.Button
	addB           *widget.Button
}

func newAddRemote(c cli.CLI, win fyne.Window, async Async) *addRemote {
	a := &addRemote{cli: c, win: win, async: async, body: container.NewVBox(),
		name: widget.NewEntry(), destination: widget.NewEntry(), command: widget.NewEntry()}
	a.destination.SetPlaceHolder("user@host")
	a.command.SetPlaceHolder(c.Command)
	for _, e := range a.fields() {
		e.OnChanged = func(string) { enableIf(a.addB, a.ready()) }
		e.OnSubmitted = func(string) { a.add() }
	}
	a.dialog = dialog.NewCustomWithoutButtons("Add a remote", fixedWidth(addRemoteWidth, a.body), win)
	a.cancelB = widget.NewButton("Cancel", a.dialog.Hide)
	a.doneB = widget.NewButton("Done", a.dialog.Hide)
	a.addB = widget.NewButton("Add", a.add)
	a.doneB.Importance, a.addB.Importance = widget.HighImportance, widget.HighImportance
	a.draw()
	return a
}

func (a *addRemote) show() {
	a.dialog.Show()
	a.win.Canvas().Focus(a.name)
}

func (a *addRemote) fields() []*widget.Entry {
	return []*widget.Entry{a.name, a.destination, a.command}
}

func (a *addRemote) ready() bool {
	return !a.connecting && strings.TrimSpace(a.name.Text) != "" && strings.TrimSpace(a.destination.Text) != ""
}

func (a *addRemote) add() {
	if !a.ready() {
		return
	}
	a.connecting, a.problem = true, ""
	a.draw()
	name, destination, command := strings.TrimSpace(a.name.Text), strings.TrimSpace(a.destination.Text), strings.TrimSpace(a.command.Text)
	a.async(func() func() {
		added, err := a.cli.RemotesAdd(name, destination, cli.RemotesAddFlags{Command: command})
		return func() {
			a.connecting, a.problem = false, errText(err)
			if err == nil {
				a.added = &added
			}
			a.draw()
		}
	})
}

func (a *addRemote) draw() {
	if a.added != nil {
		a.body.Objects = a.done(*a.added)
		a.dialog.SetButtons([]fyne.CanvasObject{a.doneB})
	} else {
		a.body.Objects = a.form()
		a.addB.SetText("Add")
		if a.connecting {
			a.addB.SetText("Connecting…")
		}
		enableIf(a.addB, a.ready())
		enableIf(a.cancelB, !a.connecting)
		a.dialog.SetButtons([]fyne.CanvasObject{a.cancelB, a.addB})
	}
	a.body.Resize(fyne.NewSize(addRemoteWidth, a.body.MinSize().Height))
	a.body.Refresh()
	a.dialog.Resize(a.dialog.MinSize())
}

func (a *addRemote) form() []fyne.CanvasObject {
	for _, e := range a.fields() {
		if a.connecting {
			e.Disable()
		} else {
			e.Enable()
		}
	}
	field := func(label, about string, e *widget.Entry) fyne.CanvasObject {
		return padded(4, 4, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil,
			container.NewCenter(fixedWidth(220, e)), lines(widget.NewLabel(label), rich(about))))
	}
	objects := []fyne.CanvasObject{card(true,
		field("Name", "What it's called here.", a.name), divider(),
		field("Address", "As you'd give it to `ssh`.", a.destination), divider(),
		field("Command (optional)", "Only if an SSH session doesn't find `"+a.cli.Command+"` there by itself.", a.command))}
	if a.problem != "" {
		objects = append(objects, errorRow(a.problem))
	}
	return objects
}

func (a *addRemote) done(added contract.RemoteAdded) []fyne.CanvasObject {
	icon := widget.NewIcon(theme.NewSuccessThemedResource(theme.ConfirmIcon()))
	return []fyne.CanvasObject{
		container.NewBorder(nil, nil, leadingIcon(icon), nil, lines(heading(added.Name+" is added", false), secondary(added.StateText))),
		card(true, padded(4, 4, rowInset-8, rowInset-8, lines(
			widget.NewLabel("Limit what your key can do there"),
			rich("On the remote, put this before your key's line in `~/.ssh/authorized_keys`:"),
			withCopy(mono(added.AuthorizedKeys), added.AuthorizedKeys)))),
	}
}
