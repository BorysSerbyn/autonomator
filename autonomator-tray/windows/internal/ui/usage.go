package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func usageView(r *contract.UsageReport, problem string) []fyne.CanvasObject {
	limit := fyne.CanvasObject(container.NewHBox())
	if r != nil && !r.TitleInBody && r.Title != "" {
		l := secondary(r.Title)
		l.Wrapping = fyne.TextWrapOff
		limit = l
	}
	objects := []fyne.CanvasObject{
		padded(6, 6, rowInset-8, rowInset-8, container.NewBorder(nil, nil,
			container.NewCenter(widget.NewIcon(primaryIcon("gauge"))), container.NewCenter(limit), heading("LLM usage", true))),
		divider(),
	}
	inset := func(o fyne.CanvasObject) fyne.CanvasObject { return padded(6, 6, rowInset-8, rowInset-8, o) }
	switch {
	case r != nil && r.TitleInBody:
		objects = append(objects, inset(secondary(r.Title)))
	case r != nil:
		objects = append(objects, reportRows(r)...)
	case problem != "":
		objects = append(objects, inset(errorRow(problem)))
	default:
		objects = append(objects, inset(container.NewHBox(spinner(), secondaryLine("Reading usage…"))))
	}
	if r != nil && r.Over && r.Reason != "" {
		objects = append(objects, inset(errorRow(r.Reason)))
	}
	return objects
}

func reportRows(r *contract.UsageReport) []fyne.CanvasObject {
	var objects []fyne.CanvasObject
	for _, w := range r.Windows {
		objects = append(objects, windowRow(w, r.LimitPercent))
	}
	var notes []fyne.CanvasObject
	for _, n := range r.Notes {
		notes = append(notes, secondary(n))
	}
	switch {
	case len(notes) > 0 && len(r.Windows) > 0:
		objects = append(objects, padded(0, 8, rowInset-8+114, rowInset-8, lines(notes...)))
	case len(notes) > 0:
		objects = append(objects, padded(-12, 6, rowInset-8, rowInset-8, lines(notes...)))
	}
	return objects
}

func measured(w contract.UsageWindow) bool { return w.UsedPercent != nil || w.SpentUSD != nil }

func windowRow(w contract.UsageWindow, limit float64) fyne.CanvasObject {
	amount := widget.NewLabel(w.Text)
	if !measured(w) {
		amount.Importance = widget.LowImportance
	}
	var share, tick *float64
	switch {
	case w.UsedPercent != nil:
		v := *w.UsedPercent / 100
		share = &v
	case w.SpentUSD != nil && w.BudgetUSD != nil && *w.BudgetUSD > 0:
		v := *w.SpentUSD / *w.BudgetUSD
		share = &v
	}
	if limit > 0 {
		t := limit / 100
		tick = &t
	}
	if w.Over {
		amount.Importance = widget.DangerImportance
	}
	return usageRow(w.Label, newUsageBar(share, tick, w.Over), amount, w.Caption)
}

func usageRow(label string, bar fyne.CanvasObject, amount *widget.Label, caption string) fyne.CanvasObject {
	amount.Alignment = fyne.TextAlignTrailing
	amount.TextStyle = fyne.TextStyle{Monospace: true}
	line := container.NewBorder(nil, nil, fixedWidth(110, widget.NewLabel(label)), fixedWidth(160, amount), bar)
	box := container.NewVBox(line)
	if caption != "" {
		box.Add(padded(-8, 0, 114, 0, secondary(caption)))
	}
	return padded(2, 2, rowInset-8, rowInset-8, box)
}

type usageBar struct {
	widget.BaseWidget
	share, tick *float64
	over        bool
}

func newUsageBar(share, tick *float64, over bool) *usageBar {
	b := &usageBar{share: share, tick: tick, over: over}
	b.ExtendBaseWidget(b)
	return b
}

func (b *usageBar) CreateRenderer() fyne.WidgetRenderer {
	track := canvas.NewRectangle(tint(theme.ColorNameForeground, 20))
	if b.share == nil {
		track.FillColor = tint(theme.ColorNameForeground, 13)
	}
	track.CornerRadius = 4
	fill := canvas.NewRectangle(theme.Color(theme.ColorNamePrimary))
	if b.over {
		fill.FillColor = theme.Color(theme.ColorNameError)
	}
	fill.CornerRadius = 4
	mark := canvas.NewRectangle(tint(theme.ColorNameForeground, 128))
	if b.tick == nil {
		mark.FillColor = color.Transparent
	}
	return &usageBarRenderer{bar: b, track: track, fill: fill, mark: mark}
}

type usageBarRenderer struct {
	bar               *usageBar
	track, fill, mark *canvas.Rectangle
}

func clamp(v float64) float32 { return float32(min(max(v, 0), 1)) }

func (r *usageBarRenderer) Layout(size fyne.Size) {
	y := (size.Height - 8) / 2
	r.track.Move(fyne.NewPos(0, y))
	r.track.Resize(fyne.NewSize(size.Width, 8))
	w := float32(0)
	if r.bar.share != nil {
		w = clamp(*r.bar.share) * size.Width
		if *r.bar.share > 0 {
			w = max(w, 6)
		}
	}
	r.fill.Move(fyne.NewPos(0, y))
	r.fill.Resize(fyne.NewSize(w, 8))
	if r.bar.tick != nil {
		r.mark.Move(fyne.NewPos(clamp(*r.bar.tick)*size.Width-1, (size.Height-14)/2))
		r.mark.Resize(fyne.NewSize(2, 14))
	}
}

func (r *usageBarRenderer) MinSize() fyne.Size { return fyne.NewSize(60, 14) }
func (r *usageBarRenderer) Refresh()           { r.Layout(r.bar.Size()) }
func (r *usageBarRenderer) Destroy()           {}
func (r *usageBarRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.track, r.fill, r.mark}
}
