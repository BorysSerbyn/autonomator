package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// copied is how long a copy button shows its tick after copying.
const copied = 1500 * time.Millisecond

// copyToClipboard puts text on the clipboard (tests replace it).
var copyToClipboard = func(s string) { fyne.CurrentApp().Clipboard().SetContent(s) }

// afterCopied runs reset (putting the copy icon back) once the tick has
// shown a moment (tests run it in step).
var afterCopied = func(reset func()) { time.AfterFunc(copied, func() { fyne.Do(reset) }) }

// copyButton is a small icon button that copies text, showing a tick for a
// moment after.
func copyButton(s string) *widget.Button {
	var b *widget.Button
	b = widget.NewButtonWithIcon("", theme.ContentCopyIcon(), func() {
		copyToClipboard(s)
		b.SetIcon(theme.ConfirmIcon())
		afterCopied(func() { b.SetIcon(theme.ContentCopyIcon()) })
	})
	b.Importance = widget.LowImportance
	return b
}

// withCopy is a block of text with its copy button at its top right.
func withCopy(obj fyne.CanvasObject, s string) fyne.CanvasObject {
	return container.NewBorder(nil, nil, nil, container.NewVBox(copyButton(s)), obj)
}
