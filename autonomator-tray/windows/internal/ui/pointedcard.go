package ui

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
)

const (
	pointedWidth = 270
	pointedPad   = 10
	pointedDot   = 8
)

type pointedCard struct {
	back  *canvas.Rectangle
	dot   *canvas.Circle
	lines *fyne.Container
}

func newPointedCard() *pointedCard {
	c := &pointedCard{back: canvas.NewRectangle(color.Transparent), dot: canvas.NewCircle(color.Transparent), lines: unlaid()}
	c.back.CornerRadius, c.back.StrokeWidth = 8, 1
	c.hide()
	return c
}

func (c *pointedCard) objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{c.back, c.lines, c.dot}
}

func (c *pointedCard) hide() { c.back.Hidden, c.dot.Hidden, c.lines.Hidden = true, true, true }

func (c *pointedCard) show(label, summary string, health color.Color, says []string, above, below fyne.Position, area fyne.Size) {
	c.back.FillColor, c.back.StrokeColor = theme.Color(theme.ColorNameOverlayBackground), tint(theme.ColorNameForeground, 40)
	c.lines.Objects = nil
	at, widest := fyne.NewPos(pointedPad, pointedPad*0.8), float32(0)
	write := func(text string, size, indent float32, bold bool, colour fyne.ThemeColorName) {
		style := fyne.TextStyle{Bold: bold}
		for _, line := range wrapped(text, size, pointedWidth-indent, style) {
			t := canvas.NewText(line, theme.Color(colour))
			t.TextSize, t.TextStyle = size, style
			t.Resize(t.MinSize())
			t.Move(at.AddXY(indent, 0))
			c.lines.Objects = append(c.lines.Objects, t)
			at.Y += t.MinSize().Height
			widest = max(widest, indent+t.MinSize().Width)
		}
		at.Y += 3
	}
	write(label, theme.TextSize(), 0, true, theme.ColorNameForeground)
	c.dot.Hidden = health == nil
	dotAt := at
	if summary != "" {
		write(summary, theme.CaptionTextSize(), pointedDot+6, false, theme.ColorNameForeground)
	}
	for _, said := range says {
		write(said, theme.CaptionTextSize(), 0, false, theme.ColorNamePlaceHolder)
	}
	size := fyne.NewSize(widest+2*pointedPad, at.Y+pointedPad*0.8-3)
	to := below.AddXY(-24, 9)
	if to.Y+size.Height > area.Height-8 {
		to.Y = above.Y - 9 - size.Height
	}
	to = fyne.NewPos(max(8, min(to.X, area.Width-size.Width-8)), max(8, to.Y))
	c.back.Hidden, c.lines.Hidden = false, false
	c.back.Move(to)
	c.back.Resize(size)
	c.lines.Move(to)
	c.lines.Resize(size)
	if health != nil {
		c.dot.FillColor = health
		c.dot.Resize(fyne.NewSquareSize(pointedDot))
		c.dot.Move(to.Add(dotAt).AddXY(0, 4))
	}
	c.back.Refresh()
	c.dot.Refresh()
	c.lines.Refresh()
}

func wrapped(text string, size, width float32, style fyne.TextStyle) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		longer := strings.TrimSpace(line + " " + word)
		if line != "" && fyne.MeasureText(longer, size, style).Width > width {
			lines, longer = append(lines, line), word
		}
		line = longer
	}
	return append(lines, line)
}
