package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
)

type modal struct {
	dialog *dialog.CustomDialog
	body   *fyne.Container
}

func showModal(win fyne.Window, title string, buttons []fyne.CanvasObject, closed func()) *modal {
	m := &modal{body: container.NewVBox()}
	scroll := container.NewVScroll(m.body)
	scroll.SetMinSize(fyne.NewSize(520, 360))
	m.dialog = dialog.NewCustomWithoutButtons(title, scroll, win)
	m.dialog.SetButtons(buttons)
	m.dialog.SetOnClosed(closed)
	m.dialog.Show()
	return m
}

func (m *modal) show(o fyne.CanvasObject) {
	m.body.Objects = []fyne.CanvasObject{o}
	m.body.Refresh()
}

func (m *modal) hide() { m.dialog.Hide() }
