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

var healthColours = map[string]fyne.ThemeColorName{
	"ok":        theme.ColorNameSuccess,
	"attention": theme.ColorNameWarning,
	"error":     theme.ColorNameError,
}

func healthDot(health string, running bool, size float32) fyne.CanvasObject {
	name, ok := healthColours[health]
	if !ok {
		name = theme.ColorNamePlaceHolder
	}
	dot := canvas.NewCircle(color.NRGBAModel.Convert(theme.Color(name)))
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

func outcomeTag(outcome, health string) fyne.CanvasObject { return tag(outcome, healthColours[health]) }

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

func listInset() float32 { return rowInset + 20 + 2*theme.Padding() + theme.IconInlineSize() }

func listRow(health string, running bool, icon fyne.Resource, first fyne.CanvasObject, rest []fyne.CanvasObject, summary, reason string, turnOn *widget.Button, open func()) *linkRow {
	var trailing []fyne.CanvasObject
	if summary != "" {
		trailing = append(trailing, rowSummary(summary, health))
	}
	if turnOn != nil {
		trailing = append(trailing, turnOn)
	}
	dot := padded(0, 0, theme.InnerPadding(), 10-theme.InnerPadding(), healthDot(health, running, 10))
	lead := container.NewHBox(dot, sized(theme.IconInlineSize(), widget.NewIcon(icon)))
	body := lines(append([]fyne.CanvasObject{first}, rest...)...)
	r := newLinkRow(open, padded(4, 4, 0, 0, besideFirst(lead, first, body)), trailing...)
	r.copies = []copyItem{{"Copy Status", summary}, {"Copy Reason", reason}}
	return r
}

func rowSummary(summary, health string) fyne.CanvasObject {
	return fixedWidth(180, summaryText(summary, health == "error"))
}

func listDivider() fyne.CanvasObject {
	return padded(0, 0, listInset(), 0, widget.NewSeparator())
}

func besideFirst(lead, first, body fyne.CanvasObject) fyne.CanvasObject {
	return container.New(&besideFirstLayout{first: first}, lead, body)
}

type besideFirstLayout struct{ first fyne.CanvasObject }

func (l *besideFirstLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	lead, body := objects[0], objects[1]
	ls := lead.MinSize()
	lead.Resize(ls)
	lead.Move(fyne.NewPos(0, (l.first.MinSize().Height-ls.Height)/2))
	x := ls.Width + theme.Padding()
	body.Move(fyne.NewPos(x, 0))
	body.Resize(fyne.NewSize(size.Width-x, size.Height))
}

func (l *besideFirstLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	ls, bs := objects[0].MinSize(), objects[1].MinSize()
	return fyne.NewSize(ls.Width+theme.Padding()+bs.Width, max(ls.Height, bs.Height))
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
