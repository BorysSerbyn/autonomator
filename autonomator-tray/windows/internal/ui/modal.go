package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
)

// modal is a dialog over the window (which can't be clicked meanwhile),
// its body scrolling and drawn again in place, its buttons kept: what a
// window asks before acting shows in one, never inline.
type modal struct {
	dialog *dialog.CustomDialog
	body   *fyne.Container
}

// showModal shows one; closed is called however it closes.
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

// show draws its body as o.
func (m *modal) show(o fyne.CanvasObject) {
	m.body.Objects = []fyne.CanvasObject{o}
	m.body.Refresh()
}

func (m *modal) hide() { m.dialog.Hide() }
