package ui

import (
	"cmp"
	"image/color"
	"math"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	zoomStep      = 1.25
	minZoom       = 0.1
	maxZoom       = 4
	readableZoom  = 0.5
	wordedZoom    = 0.5
	loopsZoom     = 0.7
	namedZoom     = 1
	wheelNotch    = 25
	graphMargin   = 24
	edgeWidth     = 1
	litEdgeWidth  = 2.5
	dotShare      = 0.35
	backdropShare = 1.4
	iconShare     = 0.75
	nameShare     = 1.7
	faded         = 0.8
)

type graphView struct {
	widget.BaseWidget
	open func(contract.RunStatusTarget)

	status  *contract.RunStatus
	zoom    float32
	origin  fyne.Position
	moved   bool
	hovered string
	group   string
	targets []graphTarget
	opening graphOpening
}

type graphOpening struct {
	smallest, below float32
	corner          bool
}

type graphTarget struct {
	contract.RunStatusDrawn
	radius float64
}

func newGraphView(opening graphOpening, open func(contract.RunStatusTarget)) *graphView {
	v := &graphView{opening: opening, open: open, zoom: 1}
	v.ExtendBaseWidget(v)
	return v
}

func (v *graphView) show(s *contract.RunStatus) {
	v.status, v.targets = s, targetsIn(s)
	if _, ok := v.target(v.hovered); !ok {
		v.hovered = ""
	}
	v.Refresh()
}

func targetsIn(s *contract.RunStatus) []graphTarget {
	if s == nil {
		return nil
	}
	radius := s.Graph.IconSize * backdropShare / 2
	if s.Graph.Loops != nil {
		radius = s.Graph.IconSize / 2
	}
	var targets []graphTarget
	for _, n := range s.Nodes {
		if d := n.Drawn; d != nil {
			targets = append(targets, graphTarget{*d, radius})
		}
	}
	if s.Graph.Loops != nil {
		for _, l := range s.Graph.Loops.Each {
			for _, e := range l.Elements {
				targets = append(targets, graphTarget{e, s.Graph.Loops.ElementSize / 2})
			}
			if l.You != nil {
				targets = append(targets, graphTarget{*l.You, s.Graph.Loops.ElementSize / 2})
			}
		}
	}
	return targets
}

func (v *graphView) target(key string) (graphTarget, bool) {
	i := slices.IndexFunc(v.targets, func(t graphTarget) bool { return t.Key == key })
	if i < 0 {
		return graphTarget{}, false
	}
	return v.targets[i], true
}

func (v *graphView) onScreen(x, y float64) fyne.Position {
	return fyne.NewPos(v.origin.X+float32(x)*v.zoom, v.origin.Y+float32(y)*v.zoom)
}

func (v *graphView) at(p fyne.Position) (graphTarget, bool) {
	for _, t := range v.targets {
		c, reach := v.onScreen(t.X, t.Y), float32(t.radius)*v.zoom
		if dx, dy := p.X-c.X, p.Y-c.Y; dx*dx+dy*dy <= reach*reach {
			return t, true
		}
	}
	return graphTarget{}, false
}

func (v *graphView) focus() map[string]bool {
	if v.status == nil || (v.hovered == "" && v.group == "") {
		return nil
	}
	in := map[string]bool{}
	for _, n := range v.status.Nodes {
		switch {
		case n.Drawn == nil:
		case v.group != "":
			in[n.Key] = n.Drawn.Group == v.group
		default:
			in[v.hovered] = true
			for _, e := range n.Drawn.Edges {
				in[e.To] = in[e.To] || n.Key == v.hovered
				in[n.Key] = in[n.Key] || e.To == v.hovered
			}
		}
	}
	return in
}

func (v *graphView) fitTo(size fyne.Size, whole bool) {
	if v.status == nil || size.Width <= 0 || size.Height <= 0 {
		return
	}
	g := v.status.Graph
	if g.Width == 0 || g.Height == 0 {
		return
	}
	size.Height -= v.opening.below
	all := min((size.Width-2*graphMargin)/float32(g.Width), (size.Height-2*graphMargin)/float32(g.Height))
	v.zoom = clampZoom(min(all, 1))
	if !whole {
		v.zoom = clampZoom(min(max(all, v.opening.smallest), 1))
	}
	v.origin = fyne.NewPos((size.Width-float32(g.Width)*v.zoom)/2, (size.Height-float32(g.Height)*v.zoom)/2)
	if v.opening.corner {
		v.origin = fyne.NewPos(max(v.origin.X, 0), max(v.origin.Y, 0))
	}
}

func (v *graphView) showWhole() {
	v.fitTo(v.Size(), true)
	v.moved = true
	v.Refresh()
}

func clampZoom(z float32) float32 { return min(max(z, minZoom), maxZoom) }

func (v *graphView) zoomBy(factor float32) {
	size := v.Size()
	v.zoomAround(factor, fyne.NewPos(size.Width/2, size.Height/2))
}

func (v *graphView) zoomAround(factor float32, p fyne.Position) {
	zoom := clampZoom(v.zoom * factor)
	scale := zoom / v.zoom
	v.origin = fyne.NewPos(p.X-(p.X-v.origin.X)*scale, p.Y-(p.Y-v.origin.Y)*scale)
	v.zoom, v.moved = zoom, true
	v.Refresh()
}

func (v *graphView) pointGroup(group string) {
	v.group = group
	v.Refresh()
}

func (v *graphView) Scrolled(ev *fyne.ScrollEvent) {
	v.zoomAround(float32(math.Pow(zoomStep, float64(ev.Scrolled.DY/wheelNotch))), ev.Position)
}

func (v *graphView) Dragged(ev *fyne.DragEvent) {
	v.origin, v.moved = v.origin.Add(ev.Dragged), true
	v.Refresh()
}

func (v *graphView) DragEnd() {}

func (v *graphView) MouseIn(ev *desktop.MouseEvent) { v.MouseMoved(ev) }

func (v *graphView) MouseMoved(ev *desktop.MouseEvent) {
	t, _ := v.at(ev.Position)
	if t.Key != v.hovered {
		v.hovered = t.Key
		v.Refresh()
	}
}

func (v *graphView) MouseOut() {
	if v.hovered != "" {
		v.hovered = ""
		v.Refresh()
	}
}

func (v *graphView) Cursor() desktop.Cursor {
	if t, ok := v.target(v.hovered); ok && t.Opens != nil {
		return desktop.PointerCursor
	}
	return desktop.DefaultCursor
}

func (v *graphView) Tapped(ev *fyne.PointEvent) {
	if t, ok := v.at(ev.Position); ok && t.Opens != nil {
		v.open(*t.Opens)
	}
}

func (v *graphView) MinSize() fyne.Size { return fyne.NewSize(200, 200) }

func (v *graphView) CreateRenderer() fyne.WidgetRenderer {
	label := canvas.NewText("", theme.Color(theme.ColorNameForeground))
	label.TextStyle = fyne.TextStyle{Bold: true}
	summary := canvas.NewText("", theme.Color(theme.ColorNamePlaceHolder))
	summary.TextSize = theme.CaptionTextSize()
	back := canvas.NewRectangle(theme.Color(theme.ColorNameOverlayBackground))
	back.CornerRadius, back.StrokeWidth, back.StrokeColor = 6, 1, tint(theme.ColorNameForeground, 40)
	return &graphRenderer{v: v, card: graphCard{back: back, label: label, summary: summary}}
}

type graphEdge struct {
	from, to string
	points   []contract.RunStatusPoint
	lines    []*canvas.Line
}

type graphNode struct {
	contract.RunStatusNode
	backdrop, dot *canvas.Circle
	icon          *canvas.Image
	name          *canvas.Text
	health        color.Color
}

type graphCard struct {
	back           *canvas.Rectangle
	label, summary *canvas.Text
}

type graphRenderer struct {
	v       *graphView
	built   *contract.RunStatus
	edges   []graphEdge
	nodes   []graphNode
	loops   *loopsDrawing
	card    graphCard
	objects []fyne.CanvasObject
}

func (r *graphRenderer) build() {
	r.built, r.edges, r.nodes, r.loops, r.objects = r.v.status, nil, nil, nil, nil
	if r.built == nil {
		return
	}
	defer func() { r.objects = append(r.objects, r.card.back, r.card.label, r.card.summary) }()
	if r.built.Graph.Loops != nil {
		r.loops = drawnLoops(r.built)
		r.objects = append(r.objects, r.loops.objects...)
		return
	}
	for _, n := range r.built.Nodes {
		if n.Drawn == nil {
			continue
		}
		for _, e := range n.Drawn.Edges {
			edge := graphEdge{from: n.Key, to: e.To, points: e.Points}
			for range max(len(e.Points)-1, 0) {
				line := canvas.NewLine(color.Transparent)
				edge.lines = append(edge.lines, line)
				r.objects = append(r.objects, line)
			}
			r.edges = append(r.edges, edge)
		}
	}
	for _, n := range r.built.Nodes {
		if n.Drawn == nil {
			continue
		}
		colour, ok := healthColours[n.Status.Health]
		if !ok {
			colour = theme.ColorNamePlaceHolder
		}
		node := graphNode{RunStatusNode: n, health: theme.Color(colour),
			backdrop: canvas.NewCircle(color.Transparent), dot: canvas.NewCircle(color.Transparent),
			icon: canvas.NewImageFromResource(graphIcon(n.Drawn.Icon)), name: canvas.NewText("", color.Transparent)}
		node.icon.FillMode = canvas.ImageFillContain
		node.name.TextSize = theme.CaptionTextSize()
		node.name.Alignment = fyne.TextAlignCenter
		r.nodes = append(r.nodes, node)
		r.objects = append(r.objects, node.backdrop, node.icon, node.dot, node.name)
	}
}

func middleTruncated(text string, size, width float32) string {
	runes, shown := []rune(text), text
	for keep := len(runes) - 1; keep > 0 && fyne.MeasureText(shown, size, fyne.TextStyle{}).Width > width; keep-- {
		shown = string(runes[:(keep+1)/2]) + "…" + string(runes[len(runes)-keep/2:])
	}
	return shown
}

func fade(c color.Color, out bool) color.Color {
	if !out {
		return c
	}
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	n.A = uint8(float32(n.A) * (1 - faded))
	return n
}

func (r *graphRenderer) place() {
	v := r.v
	if r.built == nil {
		return
	}
	if r.loops != nil {
		r.loops.place(v)
		r.placeCard()
		return
	}
	focus := v.focus()
	out := func(key string) bool { return focus != nil && !focus[key] }
	for _, e := range r.edges {
		colour, width := fade(tint(theme.ColorNameForeground, 70), out(e.from) || out(e.to)), float32(edgeWidth)
		if v.hovered != "" && (e.from == v.hovered || e.to == v.hovered) {
			colour, width = theme.Color(theme.ColorNamePrimary), litEdgeWidth
		}
		for i, line := range e.lines {
			line.Position1 = v.onScreen(e.points[i].X, e.points[i].Y)
			line.Position2 = v.onScreen(e.points[i+1].X, e.points[i+1].Y)
			line.StrokeColor, line.StrokeWidth = colour, width
		}
	}
	icon := float32(r.built.Graph.IconSize) * v.zoom
	backdrop, dot := icon*backdropShare, max(icon*dotShare, 6)
	for _, n := range r.nodes {
		c, gone := v.onScreen(n.Drawn.X, n.Drawn.Y), out(n.Key)
		n.backdrop.FillColor = fade(theme.Color(theme.ColorNameInputBackground), gone)
		n.backdrop.StrokeColor, n.backdrop.StrokeWidth = fade(tint(theme.ColorNameForeground, 50), gone), 1
		if n.Key == v.hovered {
			n.backdrop.StrokeColor, n.backdrop.StrokeWidth = theme.Color(theme.ColorNamePrimary), litEdgeWidth
		}
		n.backdrop.Resize(fyne.NewSquareSize(backdrop))
		n.backdrop.Move(c.SubtractXY(backdrop/2, backdrop/2))
		n.icon.Translucency = 0
		if gone {
			n.icon.Translucency = faded
		}
		n.icon.Resize(fyne.NewSquareSize(icon * iconShare))
		n.icon.Move(c.SubtractXY(icon*iconShare/2, icon*iconShare/2))
		n.dot.FillColor, n.dot.StrokeColor, n.dot.StrokeWidth = fade(n.health, gone), fade(theme.Color(theme.ColorNameBackground), gone), 1.5
		n.dot.Resize(fyne.NewSquareSize(dot))
		n.dot.Move(c.AddXY(backdrop/2-dot*0.8, backdrop/2-dot*0.8))
		n.name.Hidden = v.zoom < namedZoom
		n.name.Color = fade(theme.Color(theme.ColorNameForeground), gone)
		n.name.Text = middleTruncated(cmp.Or(n.Name, n.Drawn.Title), n.name.TextSize, icon*nameShare)
		width := n.name.MinSize().Width
		n.name.Move(c.AddXY(-width/2, backdrop/2+2))
		n.name.Resize(fyne.NewSize(width, n.name.MinSize().Height))
	}
	r.placeCard()
	for _, o := range r.objects {
		o.Refresh()
	}
}

func (r *graphRenderer) placeCard() {
	t, ok := r.v.target(r.v.hovered)
	r.card.back.Hidden, r.card.label.Hidden, r.card.summary.Hidden = !ok, !ok, !ok
	if !ok {
		return
	}
	pad := theme.InnerPadding()
	room := r.v.Size().Width - 2*pad
	r.card.label.Text = middleTruncated(t.Label, r.card.label.TextSize, room)
	r.card.summary.Text = middleTruncated(t.Summary, r.card.summary.TextSize, room)
	l, s := r.card.label.MinSize(), r.card.summary.MinSize()
	size := fyne.NewSize(max(l.Width, s.Width)+2*pad, l.Height+s.Height+pad)
	c, beside := r.v.onScreen(t.X, t.Y), float32(t.radius)*r.v.zoom
	at := c.AddXY(beside+8, -size.Height/2)
	if area := r.v.Size(); at.X+size.Width > area.Width {
		at.X = c.X - beside - 8 - size.Width
	}
	at.X = max(at.X, 0)
	at.Y = min(max(at.Y, 0), r.v.Size().Height-size.Height)
	r.card.back.Resize(size)
	r.card.back.Move(at)
	r.card.label.Move(at.AddXY(pad, pad/2))
	r.card.summary.Move(at.AddXY(pad, pad/2+l.Height))
	for _, o := range []fyne.CanvasObject{r.card.back, r.card.label, r.card.summary} {
		o.Refresh()
	}
}

func (r *graphRenderer) Layout(size fyne.Size) {
	if r.built != r.v.status {
		r.build()
	}
	if !r.v.moved {
		r.v.fitTo(size, false)
	}
	r.place()
}

func (r *graphRenderer) MinSize() fyne.Size { return r.v.MinSize() }

func (r *graphRenderer) Refresh() { r.Layout(r.v.Size()) }

func (r *graphRenderer) Objects() []fyne.CanvasObject { return r.objects }

func (r *graphRenderer) Destroy() {}
