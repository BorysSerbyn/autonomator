package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type remotes struct {
	cli     cli.CLI
	win     fyne.Window
	async   Async
	resized func()
	confirm func(title, message, action string, yes func())

	view     *fyne.Container
	list     contract.RemotesView
	unlisted string
	open     bool
	checking bool
	problem  string
}

func newRemotes(c cli.CLI, win fyne.Window, async Async, resized func()) *remotes {
	return &remotes{cli: c, win: win, async: async, resized: resized, confirm: confirmDialog(win), view: container.NewStack()}
}

func (r *remotes) followed(line []byte) {
	list, err := cli.Parse[contract.RemotesView](line)
	r.list, r.unlisted = list, errText(err)
	r.draw()
}

func (r *remotes) unfold() {
	r.open = true
	r.draw()
}

func (r *remotes) toggle() {
	r.open = !r.open
	r.draw()
}

func (r *remotes) check() {
	r.checking = true
	r.draw()
	r.async(func() func() {
		list, err := r.cli.RemotesCheck("")
		return func() {
			r.checking, r.problem = false, errText(err)
			if err == nil {
				r.list, r.unlisted = list, ""
			}
			r.draw()
		}
	})
}

func (r *remotes) remove(name string) {
	r.confirm("Remove "+name+"?", "Its automations and notifications are no longer shown here.", "Remove", func() {
		r.async(func() func() {
			err := r.cli.RemotesRemove(name)
			return func() {
				r.problem = errText(err)
				r.draw()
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

func (r *remotes) draw() {
	objects := []fyne.CanvasObject{r.line()}
	if r.open {
		objects = append(objects, r.rows()...)
	}
	r.view.Objects = []fyne.CanvasObject{card(false, objects...)}
	r.resized()
}

func (r *remotes) line() fyne.CanvasObject {
	health, summary := r.list.Health, r.list.Summary
	if r.unlisted != "" {
		health, summary = "error", r.unlisted
	}
	title := widget.NewLabelWithStyle("Remotes", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	about := container.NewStack()
	if summary != "" {
		said := widget.NewLabel(summary)
		whole := container.NewBorder(nil, nil, healthDot(health, false, 8), nil, said)
		about.Add(trailing(whole, whole.MinSize().Width+1))
		said.Truncation = fyne.TextTruncateEllipsis
	}
	named := container.NewHBox(container.NewCenter(sized(18, widget.NewIcon(globeIcon))), title)
	line := newDisclosure(r.open, true, r.toggle, container.NewBorder(nil, nil, named, quiet(r.list.Count), about))
	line.copies = []copyItem{{"Copy Problem", summary}}

	buttons := container.NewHBox()
	if r.open {
		check := widget.NewButton("Check", r.check)
		if r.checking {
			check.SetText("Checking…")
		}
		enableIf(check, !r.checking && len(r.list.Remotes) > 0)
		buttons.Add(container.NewCenter(check))
	}
	add := widget.NewButton("Add…", func() { newAddRemote(r.cli, r.win, r.async).show() })
	buttons.Add(container.NewCenter(add))
	return container.NewBorder(nil, nil, nil, padded(0, 0, 0, rowInset-8, buttons), line)
}

func (r *remotes) rows() []fyne.CanvasObject {
	var rows []fyne.CanvasObject
	for _, message := range []string{r.unlisted, r.problem} {
		if message != "" {
			rows = append(rows, padded(0, 0, rowInset, rowInset, errorRow(message)))
		}
	}
	if len(r.list.Remotes) == 0 && r.unlisted == "" {
		rows = append(rows, divider(), padded(0, 0, rowInset-8, rowInset-8, quiet("No remotes.")))
	}
	for _, rm := range r.list.Remotes {
		rows = append(rows, divider(), r.row(rm))
	}
	return rows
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
