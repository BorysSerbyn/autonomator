package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func extraEditor(extra contract.ExtraView, text *string, changed func()) []fyne.CanvasObject {
	editor := widget.NewMultiLineEntry()
	editor.Wrapping = fyne.TextWrapWord
	editor.SetText(*text)
	editor.SetMinRowsVisible(4)
	editor.OnChanged = func(s string) {
		*text = s
		if changed != nil {
			changed()
		}
	}
	return []fyne.CanvasObject{heading(extra.Title, false), editor, secondary(extra.Note)}
}

func openRunWithExtra(win fyne.Window, extra contract.ExtraView, can func(string) bool, dryRunLabel string, text *string, start func(action string)) {
	var m *modal
	dry := widget.NewButton(dryRunLabel, func() { m.hide(); start("dry-run") })
	run := widget.NewButton("Run", func() { m.hide(); start("run") })
	run.Importance = widget.HighImportance
	enable := func() {
		given := strings.TrimSpace(*text) != ""
		enableIf(dry, given && can("dry-run"))
		enableIf(run, given && can("run"))
	}
	m = showModal(win, extra.Label, []fyne.CanvasObject{widget.NewButton("Cancel", func() { m.hide() }), dry, run}, func() {})
	m.show(container.NewVBox(extraEditor(extra, text, enable)...))
	enable()
}

func enableIf(b *widget.Button, on bool) {
	if on {
		b.Enable()
	} else {
		b.Disable()
	}
}
