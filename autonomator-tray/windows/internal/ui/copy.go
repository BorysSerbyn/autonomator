package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const copied = 1500 * time.Millisecond

var copyToClipboard = func(s string) { fyne.CurrentApp().Clipboard().SetContent(s) }

var afterCopied = func(reset func()) { time.AfterFunc(copied, func() { fyne.Do(reset) }) }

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

func withCopy(obj fyne.CanvasObject, s string) fyne.CanvasObject {
	return container.NewBorder(nil, nil, nil, container.NewVBox(copyButton(s)), obj)
}

type copyItem struct{ label, text string }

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

func showCopyMenu(o fyne.CanvasObject, ev *fyne.PointEvent, items []copyItem) {
	m := copyMenu(items)
	if m == nil {
		return
	}
	if c := fyne.CurrentApp().Driver().CanvasForObject(o); c != nil {
		widget.ShowPopUpMenuAtPosition(m, c, ev.AbsolutePosition)
	}
}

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

func (a *copyArea) TappedSecondary(ev *fyne.PointEvent) { showCopyMenu(a, ev, a.copies) }

func selectableQuiet(s string) *widget.Label {
	l := selectable(s)
	l.Importance = widget.LowImportance
	return l
}
