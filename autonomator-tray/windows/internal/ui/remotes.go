package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type remotes struct {
	cli     cli.CLI
	async   Async
	redraw  func()
	confirm func(title, message, action string, yes func())

	listing  int
	rows     *fyne.Container
	problem  string
	checking bool

	name, destination, command string
	adding                     bool
	added                      *contract.RemoteAdded
}

func newRemotes(c cli.CLI, win fyne.Window, async Async, redraw func()) *remotes {
	return &remotes{cli: c, async: async, redraw: redraw, confirm: confirmDialog(win), rows: container.NewVBox()}
}

func (r *remotes) load() {
	r.listing++
	mine := r.listing
	r.async(func() func() {
		list, err := r.cli.RemotesList()
		return func() {
			if mine == r.listing {
				r.show(list, errText(err))
			}
		}
	})
}

func (r *remotes) show(list []contract.RunStatusRemote, unlisted string) {
	var rows []fyne.CanvasObject
	if len(list) == 0 && unlisted == "" {
		rows = append(rows, divider(), padded(0, 0, rowInset-8, rowInset-8, quiet("No remotes.")))
	}
	for _, rm := range list {
		rows = append(rows, divider(), r.row(rm))
	}
	if unlisted != "" {
		rows = append(rows, padded(0, 0, rowInset, rowInset, errorRow(unlisted)))
	}
	r.rows.Objects = rows
	r.rows.Refresh()
}

func (r *remotes) check() {
	r.checking = true
	r.redraw()
	r.async(func() func() {
		out, err := r.cli.RemotesCheck("")
		return func() {
			r.checking, r.problem = false, errText(err)
			if err == nil {
				r.listing++
				r.show(out.Remotes, "")
			}
			r.redraw()
		}
	})
}

func (r *remotes) add() {
	r.adding, r.added = true, nil
	r.redraw()
	name, destination, command := strings.TrimSpace(r.name), strings.TrimSpace(r.destination), strings.TrimSpace(r.command)
	r.async(func() func() {
		out, err := r.cli.RemotesAdd(name, destination, cli.RemotesAddFlags{Command: command})
		return func() {
			r.adding, r.problem = false, errText(err)
			if err == nil {
				r.added, r.name, r.destination, r.command = &out, "", "", ""
				r.load()
			}
			r.redraw()
		}
	})
}

func (r *remotes) remove(name string) {
	r.confirm("Remove "+name+"?", "Its automations and notifications are no longer shown here.", "Remove", func() {
		r.async(func() func() {
			err := r.cli.RemotesRemove(name)
			return func() {
				r.problem = errText(err)
				if err == nil {
					r.load()
				}
				r.redraw()
			}
		})
	})
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (r *remotes) view() fyne.CanvasObject {
	checkButton := widget.NewButton("Check", r.check)
	if r.checking {
		checkButton.SetText("Checking…")
		checkButton.Disable()
	}
	checkButton.Importance = widget.LowImportance
	objects := []fyne.CanvasObject{cardTitle("Remotes", checkButton), r.rows}
	if r.problem != "" {
		objects = append(objects, padded(0, 0, rowInset, rowInset, errorRow(r.problem)))
	}
	objects = append(objects, divider(), r.form())
	if a := r.added; a != nil {
		objects = append(objects, padded(0, 8, rowInset-8, rowInset-8, lines(
			secondary("On the remote, put this before your key's line in ~/.ssh/authorized_keys:"),
			withCopy(mono(a.AuthorizedKeys), a.AuthorizedKeys))))
	}
	return card(false, objects...)
}

func (r *remotes) row(rm contract.RunStatusRemote) fyne.CanvasObject {
	body := lines(heading(rm.Name, false), secondary(rm.Destination))
	if rm.StateText != "" {
		body.Add(secondary(rm.StateText))
	}
	for _, line := range problemLines(rm.Problems) {
		body.Add(line)
	}
	name := rm.Name
	remove := widget.NewButton("Remove…", func() { r.remove(name) })
	remove.Importance = widget.LowImportance
	return padded(4, 4, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, container.NewCenter(remove), body))
}

func (r *remotes) form() fyne.CanvasObject {
	field := func(placeholder string, value *string) *widget.Entry {
		e := widget.NewEntry()
		e.SetPlaceHolder(placeholder)
		e.SetText(*value)
		e.OnChanged = func(s string) { *value = s }
		return e
	}
	addButton := widget.NewButton("Add", r.add)
	if r.adding {
		addButton.SetText("Adding…")
		addButton.Disable()
	}
	fields := container.NewGridWithColumns(3, field("Name", &r.name), field("user@host", &r.destination),
		field("Command (optional)", &r.command))
	return padded(4, 8, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, addButton, fields))
}
