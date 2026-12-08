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

// copyItem is a context menu's Copy item: what it says ("Copy Reason") and
// the text it copies (empty: no item).
type copyItem struct{ label, text string }

// copyMenu is a dense row's context menu, copying its status and reason
// where a copy button per row would clutter it; nil when there's nothing to
// copy.
func copyMenu(items []copyItem) *fyne.Menu {
	var menu []*fyne.MenuItem
	for _, it := range items {
		if it.text == "" {
			continue
		}
		s := it.text
		menu = append(menu, fyne.NewMenuItem(it.label, func() { copyToClipboard(s) }))
	}
	if len(menu) == 0 {
		return nil
	}
	return fyne.NewMenu("", menu...)
}

// showCopyMenu shows o's copy menu where it was right-clicked.
func showCopyMenu(o fyne.CanvasObject, ev *fyne.PointEvent, items []copyItem) {
	m := copyMenu(items)
	if m == nil {
		return
	}
	if c := fyne.CurrentApp().Driver().CanvasForObject(o); c != nil {
		widget.ShowPopUpMenuAtPosition(m, c, ev.AbsolutePosition)
	}
}

// copyArea is content a right-click copies texts of (copyMenu): a dense row
// that isn't a button.
type copyArea struct {
	widget.BaseWidget
	content fyne.CanvasObject
	copies  []copyItem
}

func newCopyArea(content fyne.CanvasObject, copies ...copyItem) *copyArea {
	a := &copyArea{content: content, copies: copies}
	a.ExtendBaseWidget(a)
	return a
}

func (a *copyArea) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(a.content) }

// TappedSecondary shows its copy menu.
func (a *copyArea) TappedSecondary(ev *fyne.PointEvent) { showCopyMenu(a, ev, a.copies) }

// selectableQuiet is quieter text that wraps and can be selected (⌘C or
// Ctrl+C copies a selection): a status's reason.
func selectableQuiet(s string) *widget.Label {
	l := selectable(s)
	l.Importance = widget.LowImportance
	return l
}
