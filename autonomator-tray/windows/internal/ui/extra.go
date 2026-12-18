package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func extraEditor(extra contract.ExtraView, optional bool, text string, changed func(string)) []fyne.CanvasObject {
	title := extra.Title
	if optional {
		title += " (optional)"
	}
	editor := widget.NewMultiLineEntry()
	editor.Wrapping = fyne.TextWrapWord
	editor.SetText(text)
	editor.SetMinRowsVisible(4)
	editor.OnChanged = changed
	return []fyne.CanvasObject{heading(title, false), editor, secondary(extra.Note)}
}

func openRunWithExtra(win fyne.Window, extra contract.ExtraView, can func(string) bool, dryRunLabel string, start func(action, text string)) {
	var m *modal
	text := ""
	dry := widget.NewButton(dryRunLabel, func() { m.hide(); start("dry-run", text) })
	run := widget.NewButton("Run", func() { m.hide(); start("run", text) })
	run.Importance = widget.HighImportance
	enable := func() {
		for b, action := range map[*widget.Button]string{dry: "dry-run", run: "run"} {
			if can(action) && strings.TrimSpace(text) != "" {
				b.Enable()
			} else {
				b.Disable()
			}
		}
	}
	m = showModal(win, extra.Label, []fyne.CanvasObject{widget.NewButton("Cancel", func() { m.hide() }), dry, run}, func() {})
	m.show(container.NewVBox(extraEditor(extra, false, text, func(s string) { text = s; enable() })...))
	enable()
}
