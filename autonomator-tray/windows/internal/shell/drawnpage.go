package shell

import (
	"context"
	"log"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

type DrawnPages map[string]func(whileShown context.Context) fyne.CanvasObject

func (pages DrawnPages) view(id string) View {
	draw, ok := pages[id]
	if !ok {
		log.Printf("nothing draws the page %q in this window", id)
		draw = func(context.Context) fyne.CanvasObject {
			return container.NewCenter(widget.NewLabel("This version of the window can't show this page."))
		}
	}
	return &drawnPage{draw: draw}
}

type drawnPage struct {
	draw    func(whileShown context.Context) fyne.CanvasObject
	leave   context.CancelFunc
	content fyne.CanvasObject
}

func (p *drawnPage) Load() {
	if p.leave == nil {
		var whileShown context.Context
		whileShown, p.leave = context.WithCancel(context.Background())
		p.content = p.draw(whileShown)
	}
}

func (p *drawnPage) Left() {
	if p.leave != nil {
		p.leave()
		p.leave = nil
	}
}

func (p *drawnPage) Content() fyne.CanvasObject { return p.content }
