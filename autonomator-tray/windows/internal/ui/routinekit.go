package ui

import (
	"image/color"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

var healthColours = map[string]color.NRGBA{
	"ok":        {R: 0x34, G: 0xC7, B: 0x59, A: 0xFF},
	"attention": {R: 0xFF, G: 0xCC, B: 0x00, A: 0xFF},
	"error":     {R: 0xFF, G: 0x3B, B: 0x30, A: 0xFF},
	"none":      {R: 0x8E, G: 0x8E, B: 0x93, A: 0xFF},
}

func healthDot(health string, running bool, size float32) fyne.CanvasObject {
	c, ok := healthColours[health]
	if !ok {
		c = healthColours["none"]
	}
	dot := canvas.NewCircle(c)
	dot.StrokeColor = tint(theme.ColorNameForeground, 30)
	dot.StrokeWidth = 0.5
	var shown fyne.CanvasObject = dot
	if running {
		shown = newPulsingDot(dot)
	}
	return container.NewCenter(sized(size, shown))
}

type pulsingDot struct {
	widget.BaseWidget
	dot *canvas.Circle
}

func newPulsingDot(dot *canvas.Circle) *pulsingDot {
	p := &pulsingDot{dot: dot}
	p.ExtendBaseWidget(p)
	return p
}

func (p *pulsingDot) CreateRenderer() fyne.WidgetRenderer {
	bright := p.dot.FillColor.(color.NRGBA)
	pulse := fyne.NewAnimation(tray.PulseInterval, func(f float32) {
		c := bright
		c.A = uint8(float32(bright.A) * (1 - f*(1-tray.DimAlpha)))
		p.dot.FillColor = c
		p.dot.Refresh()
	})
	pulse.AutoReverse, pulse.RepeatCount, pulse.Curve = true, fyne.AnimationRepeatForever, fyne.AnimationEaseInOut
	pulse.Start()
	return pulseRenderer{widget.NewSimpleRenderer(p.dot), pulse}
}

type pulseRenderer struct {
	fyne.WidgetRenderer
	pulse *fyne.Animation
}

func (r pulseRenderer) Destroy() { r.pulse.Stop() }

func outcomeColour(outcome string) fyne.ThemeColorName {
	switch outcome {
	case "success":
		return theme.ColorNameSuccess
	case "failed", "needs-reauth", "missed", "interrupted":
		return theme.ColorNameError
	case "skipped", "stopped":
		return theme.ColorNameWarning
	case "running", "queued":
		return theme.ColorNamePrimary
	}
	return ""
}

func outcomeTag(outcome string) fyne.CanvasObject { return tag(outcome, outcomeColour(outcome)) }

type linkRow struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	trailing []fyne.CanvasObject
	open     func()
	hover    *canvas.Rectangle
	copies   []copyItem
}

func newLinkRow(open func(), content fyne.CanvasObject, trailing ...fyne.CanvasObject) *linkRow {
	r := &linkRow{content: content, trailing: trailing, open: open, hover: canvas.NewRectangle(color.Transparent)}
	r.ExtendBaseWidget(r)
	return r
}

func (r *linkRow) CreateRenderer() fyne.WidgetRenderer {
	right := container.NewHBox()
	for _, t := range r.trailing {
		right.Add(container.NewCenter(t))
	}
	right.Add(container.NewCenter(chevron(false)))
	row := container.NewBorder(nil, nil, nil, right, r.content)
	return widget.NewSimpleRenderer(container.NewStack(r.hover, padded(4, 4, rowInset-theme.InnerPadding(), rowInset, row)))
}

const listInset = rowInset + 10 + 10

func listRow(health string, running bool, content fyne.CanvasObject, summary, reason string, turnOn *widget.Button, open func()) *linkRow {
	var trailing []fyne.CanvasObject
	if summary != "" {
		trailing = append(trailing, fixedWidth(180, summaryText(summary, health == "error")))
	}
	if turnOn != nil {
		trailing = append(trailing, turnOn)
	}
	dot := padded(0, 0, theme.InnerPadding(), 10-theme.InnerPadding(), healthDot(health, running, 10))
	r := newLinkRow(open, container.NewBorder(nil, nil, dot, nil, content), trailing...)
	r.copies = []copyItem{{"Copy Status", summary}, {"Copy Reason", reason}}
	return r
}

func listDivider() fyne.CanvasObject {
	return padded(0, 0, listInset, 0, widget.NewSeparator())
}

func (r *linkRow) Tapped(*fyne.PointEvent) { r.open() }

func (r *linkRow) TappedSecondary(ev *fyne.PointEvent) { showCopyMenu(r, ev, r.copies) }

func (r *linkRow) MouseIn(*desktop.MouseEvent) {
	r.hover.FillColor = theme.Color(theme.ColorNameHover)
	r.hover.Refresh()
}

func (r *linkRow) MouseMoved(*desktop.MouseEvent) {}

func (r *linkRow) MouseOut() {
	r.hover.FillColor = color.Transparent
	r.hover.Refresh()
}

func (r *linkRow) Cursor() desktop.Cursor { return desktop.PointerCursor }

func segmented(choices []string, chosen string, choose func(string), disabled ...string) fyne.CanvasObject {
	row := container.NewHBox()
	for _, c := range choices {
		b := offer(widget.NewButton(c, func() { choose(c) }), !slices.Contains(disabled, c))
		if c == chosen {
			b.Importance = widget.HighImportance
		}
		row.Add(b)
	}
	return container.NewCenter(row)
}

func cardTitle(title string, trailing ...fyne.CanvasObject) fyne.CanvasObject {
	right := container.NewHBox()
	for _, t := range trailing {
		right.Add(container.NewCenter(t))
	}
	return padded(4, 0, rowInset-8, rowInset-8, container.NewBorder(nil, nil, nil, right, heading(title, false)))
}

func quiet(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.Importance = widget.LowImportance
	return l
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return itoa(n) + " " + many
}
