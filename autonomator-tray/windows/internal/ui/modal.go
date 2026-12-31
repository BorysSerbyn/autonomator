package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
)

type modal struct {
	win    fyne.Window
	dialog *dialog.CustomDialog
	scroll *container.Scroll
	body   *fyne.Container
}

func showModal(win fyne.Window, title string, buttons []fyne.CanvasObject, closed func()) *modal {
	m := &modal{win: win, body: container.NewVBox()}
	m.scroll = container.NewVScroll(m.body)
	m.scroll.SetMinSize(fyne.NewSize(min(520, win.Canvas().Size().Width-4*rowInset), 360))
	m.dialog = dialog.NewCustomWithoutButtons(title, m.scroll, win)
	m.dialog.SetButtons(buttons)
	m.dialog.SetOnClosed(closed)
	m.dialog.Show()
	return m
}

func (m *modal) show(o fyne.CanvasObject) {
	m.body.Objects = []fyne.CanvasObject{o}
	m.body.Refresh()
	least := m.dialog.MinSize()
	tall := least.Height - m.scroll.MinSize().Height + m.body.MinSize().Height
	m.dialog.Resize(fyne.NewSize(least.Width, min(tall, m.win.Canvas().Size().Height-2*rowInset)))
	if over := m.win.Canvas().Overlays().Top(); over != nil {
		over.Refresh()
	}
}

func (m *modal) hide() { m.dialog.Hide() }
