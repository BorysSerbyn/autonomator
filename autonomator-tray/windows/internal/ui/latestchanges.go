package ui

import (
	"image/color"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	latestMore     = 70
	latestPeek     = 10
	latestGap      = 1
	latestWidth    = 262
	latestTextSize = 11.5
	latestMark     = 26
	latestPad      = 6
	latestRoom     = 680
	latestBelow    = 56
	latestBeside   = 26
)

func unlaid(objects ...fyne.CanvasObject) *fyne.Container { return &fyne.Container{Objects: objects} }

type latestList struct {
	scroll *container.Scroll
	shown  string
	at     float32
}

func newLatestList() *latestList { return &latestList{scroll: container.NewVScroll(unlaid())} }

func (l *latestList) lists(rows []*latestRow, beyond float32) {
	each, top, from := container.New(layout.NewCustomPaddedVBoxLayout(latestGap)), float32(0), float32(0)
	on := rows[max(0, slices.IndexFunc(rows, func(r *latestRow) bool { return r.shown }))]
	for _, r := range rows {
		if r == on {
			from = top
		}
		each.Add(r)
		top += r.MinSize().Height + latestGap
	}
	all, tall := each.MinSize(), on.MinSize().Height
	size := fyne.NewSize(all.Width, min(all.Height, tall+beyond))
	each.Resize(all)
	l.scroll.Content = each
	l.scroll.SetMinSize(size)
	l.scroll.Resize(size)
	if on.change.Key != l.shown || from != l.at {
		l.scroll.Offset.Y = max(from+tall-size.Height, min(from, l.scroll.Offset.Y))
	}
	l.shown, l.at = on.change.Key, from
	l.scroll.Refresh()
}

func latestChanges(v *evaluatorsView) fyne.CanvasObject {
	if v.now == nil {
		return unlaid()
	}
	width, beyond := float32(latestWidth), float32(latestMore)
	if v.narrow {
		width = v.size.Width - latestBeside - overlaid(container.NewStack()).MinSize().Width
	}
	if v.narrow || v.size.Height < latestRoom {
		beyond = latestPeek
	}
	var rows []*latestRow
	for _, c := range v.now.Changes {
		if !c.Quiet {
			rows = append(rows, newLatestRow(c, c.Key == v.shown(), width-2*latestPad, func() { v.replayed(c.Key) }))
		}
	}
	if len(rows) == 0 {
		return unlaid()
	}
	v.latest.lists(rows, beyond)
	if v.narrow {
		strip := overlaid(padded(latestPad, latestPad, latestPad, latestPad, v.latest.scroll))
		v.below = strip.MinSize().Height + latestBelow
		return container.New(asWideAsGiven{}, strip)
	}
	title := said("Latest changes", 11, true, theme.ColorNamePlaceHolder)
	return right(overlaid(padded(8, latestPad, latestPad, latestPad, container.New(layout.NewCustomPaddedVBoxLayout(4), padded(0, 0, latestPad, 0, title), v.latest.scroll))))
}

type asWideAsGiven struct{}

func (asWideAsGiven) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, objects[0].MinSize().Height)
}

func (asWideAsGiven) Layout(objects []fyne.CanvasObject, size fyne.Size) { objects[0].Resize(size) }

func said(text string, size float32, bold bool, colour fyne.ThemeColorName) *canvas.Text {
	t := canvas.NewText(text, theme.Color(colour))
	t.TextSize, t.TextStyle.Bold = size, bold
	return t
}

type latestRow struct {
	widget.BaseWidget
	change contract.RunStatusChange
	shown  bool
	width  float32
	replay func()
	back   *canvas.Rectangle
}

func newLatestRow(c contract.RunStatusChange, shown bool, width float32, replay func()) *latestRow {
	r := &latestRow{change: c, shown: shown, width: width, replay: replay, back: canvas.NewRectangle(color.Transparent)}
	r.back.CornerRadius = 6
	r.back.SetMinSize(fyne.NewSize(width, 0))
	if shown {
		r.back.FillColor = tint(theme.ColorNamePrimary, 28)
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *latestRow) CreateRenderer() fyne.WidgetRenderer {
	inside := r.width - 2*latestPad
	name, at := said(r.change.Name, 12, r.shown, theme.ColorNameForeground), said(r.change.At, 11, false, theme.ColorNameDisabled)
	top := container.NewHBox(name)
	if !r.shown {
		room := inside - name.MinSize().Width - at.MinSize().Width - 4*theme.Padding()
		what := said(r.change.What, 11, false, theme.ColorNamePlaceHolder)
		what.Text = endTruncated(what.Text, what.TextSize, room)
		top.Add(what)
	}
	top.Add(layout.NewSpacer())
	top.Add(at)
	lines := container.New(layout.NewCustomPaddedVBoxLayout(4), top)
	if r.shown {
		for _, did := range []struct {
			text string
			mark fyne.CanvasObject
		}{{r.change.Changed, markOf(0)}, {r.change.New, markOf(1)}, {r.change.Same, markOf(2)}} {
			if did.text != "" {
				lines.Add(container.NewBorder(nil, nil, did.mark, nil, paragraph(did.text, latestTextSize, inside-latestMark-2*theme.Padding(), theme.ColorNameForeground)))
			}
		}
		lines.Add(paragraph(r.change.Took, 11, inside, theme.ColorNameDisabled))
	}
	return widget.NewSimpleRenderer(container.NewStack(r.back, padded(4, 4, latestPad, latestPad, lines)))
}

func paragraph(text string, size, width float32, colour fyne.ThemeColorName) fyne.CanvasObject {
	lines := container.New(layout.NewCustomPaddedVBoxLayout(0))
	for _, line := range wrapped(text, size, width, fyne.TextStyle{}) {
		lines.Add(said(line, size, false, colour))
	}
	return lines
}

func endTruncated(text string, size, width float32) string {
	shown := text
	for runes := []rune(text); len(runes) > 0 && fyne.MeasureText(shown, size, fyne.TextStyle{}).Width > width; {
		runes = runes[:len(runes)-1]
		shown = string(runes) + "…"
	}
	return shown
}

func markOf(did int) fyne.CanvasObject {
	blue := theme.Color(theme.ColorNamePrimary)
	room := canvas.NewRectangle(color.Transparent)
	room.SetMinSize(fyne.NewSize(latestMark, 14))
	mark := unlaid()
	put := func(o fyne.CanvasObject, x, y, width, height float32) {
		o.Move(fyne.NewPos(x, y))
		o.Resize(fyne.NewSize(width, height))
		mark.Add(o)
	}
	if did == 0 {
		put(canvas.NewCircle(blue), 5.5, 4, 7, 7)
		return container.NewStack(room, mark)
	}
	pill := canvas.NewRectangle(blue)
	pill.CornerRadius = 4.5
	if did == 2 {
		pill.FillColor, pill.StrokeColor, pill.StrokeWidth = theme.Color(theme.ColorNameOverlayBackground), blue, 1.3
		put(canvas.NewRectangle(blue), 20.5, 5.4, 5, 1.3)
		put(canvas.NewRectangle(blue), 20.5, 8.6, 5, 1.3)
	}
	put(pill, 1, 3, 16, 9)
	return container.NewStack(room, mark)
}

func (r *latestRow) Tapped(*fyne.PointEvent) { r.replay() }

func (r *latestRow) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (r *latestRow) MouseIn(*desktop.MouseEvent) { r.hover(theme.Color(theme.ColorNameHover)) }

func (r *latestRow) MouseMoved(*desktop.MouseEvent) {}

func (r *latestRow) MouseOut() { r.hover(color.Transparent) }

func (r *latestRow) hover(c color.Color) {
	if !r.shown {
		r.back.FillColor = c
		r.back.Refresh()
	}
}
