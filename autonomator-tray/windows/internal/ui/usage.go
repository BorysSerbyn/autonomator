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

func reportRows(r *contract.UsageReport) []fyne.CanvasObject {
	var rows []fyne.CanvasObject
	for i, w := range r.Windows {
		var captions []string
		if w.Caption != "" {
			captions = []string{w.Caption}
		}
		if i == len(r.Windows)-1 {
			captions = append(captions, r.Notes...)
		}
		rows = append(rows, windowRow(w, r.LimitPercent, captions))
	}
	return rows
}

func windowRow(w contract.UsageWindow, limit float64, captions []string) fyne.CanvasObject {
	amount := widget.NewLabel(w.Text)
	if w.UsedPercent == nil && w.SpentUSD == nil {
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
	amount.Alignment = fyne.TextAlignTrailing
	amount.TextStyle = fyne.TextStyle{Monospace: true}
	line := container.NewBorder(nil, nil, fixedWidth(110, widget.NewLabel(w.Label)), fixedWidth(160, amount), newUsageBar(share, tick, w.Over))
	box := lines(line)
	for _, c := range captions {
		box.Add(padded(0, 0, 106, 0, secondary(c)))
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
