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
)

type pointedCard struct {
	back  *canvas.Rectangle
	lines *fyne.Container
}

func newPointedCard() *pointedCard {
	c := &pointedCard{back: canvas.NewRectangle(color.Transparent), lines: unlaid()}
	c.back.CornerRadius, c.back.StrokeWidth = 8, 1
	c.hide()
	return c
}

func (c *pointedCard) objects() []fyne.CanvasObject { return []fyne.CanvasObject{c.back, c.lines} }

func (c *pointedCard) hide() { c.back.Hidden, c.lines.Hidden = true, true }

func (c *pointedCard) show(label string, says []string, does string, at fyne.Position, area fyne.Size) {
	c.back.FillColor, c.back.StrokeColor = theme.Color(theme.ColorNameOverlayBackground), tint(theme.ColorNameForeground, 40)
	c.lines.Objects = nil
	to, widest := fyne.NewPos(pointedPad, pointedPad*0.8), float32(0)
	write := func(text string, size float32, bold bool, colour fyne.ThemeColorName) {
		for _, line := range wrapped(text, size, pointedWidth, fyne.TextStyle{Bold: bold}) {
			t := said(line, size, bold, colour)
			t.Resize(t.MinSize())
			t.Move(to)
			c.lines.Objects = append(c.lines.Objects, t)
			to.Y += t.MinSize().Height
			widest = max(widest, t.MinSize().Width)
		}
		to.Y += 3
	}
	write(label, theme.TextSize(), true, theme.ColorNameForeground)
	for _, paragraph := range says {
		write(paragraph, theme.CaptionTextSize(), false, theme.ColorNamePlaceHolder)
	}
	if does != "" {
		write(does, theme.CaptionTextSize(), false, theme.ColorNamePrimary)
	}
	size := fyne.NewSize(widest+2*pointedPad, to.Y+pointedPad*0.8-3)
	beside := at.AddXY(16, 14)
	if beside.X+size.Width > area.Width {
		beside.X = at.X - size.Width - 14
	}
	beside = fyne.NewPos(max(6, min(beside.X, area.Width-size.Width-6)), max(6, min(beside.Y, area.Height-size.Height-6)))
	c.back.Hidden, c.lines.Hidden = false, false
	for _, o := range c.objects() {
		o.Move(beside)
		o.Resize(size)
		o.Refresh()
	}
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
