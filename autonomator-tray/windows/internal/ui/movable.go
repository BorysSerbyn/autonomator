package ui

import "fyne.io/fyne/v2"

const (
	zoomStep   = 1.25
	minZoom    = 0.1
	maxZoom    = 4
	wheelNotch = 25
)

type movable struct {
	zoom   float32
	origin fyne.Position
	moved  bool
}

func clampZoom(z float32) float32 { return min(max(z, minZoom), maxZoom) }

func (m *movable) onScreen(x, y float64) fyne.Position {
	return fyne.NewPos(m.origin.X+float32(x)*m.zoom, m.origin.Y+float32(y)*m.zoom)
}

func (m *movable) inDrawing(p fyne.Position) (x, y float64) {
	return float64((p.X - m.origin.X) / m.zoom), float64((p.Y - m.origin.Y) / m.zoom)
}

func (m *movable) zoomedAround(factor float32, p fyne.Position) {
	zoom := clampZoom(m.zoom * factor)
	scale := zoom / m.zoom
	m.origin = fyne.NewPos(p.X-(p.X-m.origin.X)*scale, p.Y-(p.Y-m.origin.Y)*scale)
	m.zoom, m.moved = zoom, true
}

func (m *movable) movedBy(d fyne.Delta) { m.origin, m.moved = m.origin.Add(d), true }
