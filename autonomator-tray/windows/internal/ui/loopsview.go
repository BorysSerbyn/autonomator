package ui

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	loopLine   = 1.3
	heavyLine  = 2.2
	headLength = 7
	headWidth  = 6.8
	heavyHead  = 1.25
	dashLength = 2
	dashGap    = 5
	hatchPitch = 8
	glyphShare = 0.6
	loopDot    = 13
	leastDot   = 6
)

type loopsDrawing struct {
	pieces  []loopPiece
	objects []fyne.CanvasObject
}

type loopPiece struct {
	group string
	place func(v *graphView, gone bool)
}

func drawnLoops(s *contract.RunStatus) *loopsDrawing {
	d, g, l := &loopsDrawing{}, s.Graph, s.Graph.Loops
	nodes := map[string]contract.RunStatusNode{}
	for _, n := range s.Nodes {
		if n.Drawn != nil {
			nodes[n.Key] = n
		}
	}
	for _, o := range l.Outside {
		d.outside(o)
		d.words("", &o.Words, l, l.TextSize, false, theme.ColorNamePlaceHolder)
	}
	for _, each := range l.Each {
		if each.Frame != nil {
			d.frame(each.Group, *each.Frame)
		}
	}
	for _, each := range l.Each {
		for _, line := range each.Lines {
			d.line(each.Group, line)
		}
	}
	for _, each := range l.Each {
		group := each.Group
		for _, key := range each.Things {
			n, ok := nodes[key]
			if !ok {
				continue
			}
			d.circle(group, key, n.Drawn.X, n.Drawn.Y, g.IconSize, each.Open)
			d.icon(group, n.Drawn.Icon, n.Drawn.X, n.Drawn.Y, g.IconSize*glyphShare, theme.ColorNameForeground, 0)
			d.health(group, n, g.IconSize)
			d.words(group, n.Drawn.Name, l, l.NameSize, true, theme.ColorNameForeground)
		}
		for _, e := range each.Elements {
			d.circle(group, e.Key, e.X, e.Y, l.ElementSize, each.Open)
			d.icon(group, e.Icon, e.X, e.Y, l.ElementSize*glyphShare, theme.ColorNameForeground, 0)
			d.words(group, e.Name, l, l.TextSize, false, theme.ColorNameForeground)
			d.words(group, e.Wake, l, l.TextSize, false, theme.ColorNamePlaceHolder)
		}
		if y := each.You; y != nil {
			d.icon(group, y.Icon, y.X, y.Y, l.ElementSize, theme.ColorNamePlaceHolder, 0)
		}
		if e := each.End; e != nil {
			d.circle(group, "", e.X, e.Y, e.Size, true)
			d.words(group, &e.Words, l, l.TextSize, true, theme.ColorNameForeground)
		}
	}
	return d
}

func (d *loopsDrawing) place(v *graphView) {
	for _, p := range d.pieces {
		p.place(v, v.group != "" && p.group != "" && p.group != v.group)
	}
}

func (d *loopsDrawing) add(group string, place func(v *graphView, gone bool), objects ...fyne.CanvasObject) {
	d.pieces = append(d.pieces, loopPiece{group, place})
	d.objects = append(d.objects, objects...)
}

func (d *loopsDrawing) outside(o contract.RunStatusOutside) {
	edge := canvas.NewLine(color.Transparent)
	var hatch []*canvas.Line
	objects := []fyne.CanvasObject{edge}
	for x := o.Hatch; x+o.Depth <= o.X+o.Width; x += hatchPitch {
		stripe := canvas.NewLine(color.Transparent)
		hatch, objects = append(hatch, stripe), append(objects, stripe)
	}
	d.add("", func(v *graphView, _ bool) {
		edge.StrokeColor, edge.StrokeWidth = theme.Color(theme.ColorNameInputBorder), loopLine
		edge.Position1, edge.Position2 = v.onScreen(o.X, o.Y), v.onScreen(o.X+o.Width, o.Y)
		edge.Refresh()
		for i, stripe := range hatch {
			x := o.Hatch + float64(i)*hatchPitch
			stripe.StrokeColor, stripe.StrokeWidth = tint(theme.ColorNameForeground, 26), 1
			stripe.Position1, stripe.Position2 = v.onScreen(x, o.Y+o.Depth), v.onScreen(x+o.Depth, o.Y)
			stripe.Refresh()
		}
	}, objects...)
}

func (d *loopsDrawing) frame(group string, f contract.RunStatusFrame) {
	box := canvas.NewRectangle(color.Transparent)
	d.add(group, func(v *graphView, gone bool) {
		box.FillColor, box.StrokeColor, box.StrokeWidth = fade(tint(theme.ColorNameInputBackground, 140), gone), fade(tint(theme.ColorNameForeground, 60), gone), 1
		box.CornerRadius = float32(f.Radius) * v.zoom
		box.Move(v.onScreen(f.X, f.Y))
		box.Resize(fyne.NewSize(float32(f.Width)*v.zoom, float32(f.Height)*v.zoom))
		box.Refresh()
	}, box)
}

type stroke struct {
	from, to fyne.Position
	bend     []fyne.Position
	object   fyne.CanvasObject
}

func (d *loopsDrawing) line(group string, l contract.RunStatusLine) {
	if len(l.Points) < 2 {
		return
	}
	at := func(p contract.RunStatusPoint) fyne.Position { return fyne.NewPos(float32(p.X), float32(p.Y)) }
	var strokes []stroke
	for i, p := range l.Points[1:] {
		s := stroke{from: at(l.Points[i].RunStatusPoint), to: at(p.RunStatusPoint)}
		for _, control := range p.Bend {
			s.bend = append(s.bend, at(control))
		}
		if l.Dotted {
			strokes = append(strokes, dashes(s)...)
			continue
		}
		strokes = append(strokes, s)
	}
	long, half := float32(headLength), float32(headWidth/2)
	if l.Heavy {
		long, half = long*heavyHead, half*heavyHead
	}
	var head []fyne.Position
	var tip *canvas.ArbitraryPolygon
	if l.Arrow {
		last := &strokes[len(strokes)-1]
		before := last.from
		if len(last.bend) > 0 {
			before = last.bend[len(last.bend)-1]
		}
		along := unit(before, last.to)
		across := fyne.NewPos(-along.Y, along.X)
		base := last.to.SubtractXY(along.X*long, along.Y*long)
		head = []fyne.Position{last.to, base.AddXY(across.X*half, across.Y*half), base.SubtractXY(across.X*half, across.Y*half)}
		last.to = last.to.SubtractXY(along.X*long/2, along.Y*long/2)
		if len(last.bend) > 0 {
			last.bend[len(last.bend)-1] = last.bend[len(last.bend)-1].SubtractXY(along.X*long/2, along.Y*long/2)
		}
		tip = canvas.NewArbitraryPolygon(nil, color.Transparent)
	}
	var objects []fyne.CanvasObject
	for i := range strokes {
		strokes[i].object = canvas.NewLine(color.Transparent)
		if len(strokes[i].bend) > 0 {
			strokes[i].object = &canvas.BezierCurve{}
		}
		objects = append(objects, strokes[i].object)
	}
	if tip != nil {
		objects = append(objects, tip)
	}
	d.add(group, func(v *graphView, gone bool) {
		width, line, end := max(loopLine*v.zoom, 1), fade(theme.Color(theme.ColorNameDisabled), gone), fade(theme.Color(theme.ColorNamePlaceHolder), gone)
		if l.Heavy {
			width, line = max(heavyLine*v.zoom, 1.8), fade(theme.Color(theme.ColorNameForeground), gone)
			end = line
		}
		shown := func(p fyne.Position) fyne.Position { return v.onScreen(float64(p.X), float64(p.Y)) }
		for _, s := range strokes {
			switch o := s.object.(type) {
			case *canvas.Line:
				o.StrokeColor, o.StrokeWidth, o.Position1, o.Position2 = line, width, shown(s.from), shown(s.to)
			case *canvas.BezierCurve:
				o.StrokeColor, o.StrokeWidth = line, width
				within := boxed(o, width, shown(s.from), shown(s.to), shown(s.bend[0]), shown(s.bend[1]))
				o.StartPoint, o.EndPoint, o.ControlPoints = within[0], within[1], within[2:]
			}
			s.object.Refresh()
		}
		if tip != nil {
			tip.FillColor = end
			tip.Points = boxed(tip, 1, shown(head[0]), shown(head[1]), shown(head[2]))
			tip.Refresh()
		}
	}, objects...)
}

func dashes(s stroke) (dashed []stroke) {
	along := unit(s.from, s.to)
	length := float32(math.Hypot(float64(s.to.X-s.from.X), float64(s.to.Y-s.from.Y)))
	for at := float32(0); at < length; at += dashLength + dashGap {
		end := min(at+dashLength, length)
		dashed = append(dashed, stroke{from: s.from.AddXY(along.X*at, along.Y*at), to: s.from.AddXY(along.X*end, along.Y*end)})
	}
	return dashed
}

func unit(from, to fyne.Position) fyne.Position {
	d := to.Subtract(from)
	length := float32(math.Hypot(float64(d.X), float64(d.Y)))
	return fyne.NewPos(d.X/length, d.Y/length)
}

func boxed(o fyne.CanvasObject, margin float32, points ...fyne.Position) []fyne.Position {
	low, high := points[0], points[0]
	for _, p := range points {
		low, high = fyne.NewPos(min(low.X, p.X), min(low.Y, p.Y)), fyne.NewPos(max(high.X, p.X), max(high.Y, p.Y))
	}
	low = low.SubtractXY(margin, margin)
	o.Move(low)
	o.Resize(fyne.NewSize(high.X-low.X+margin, high.Y-low.Y+margin))
	within := make([]fyne.Position, len(points))
	for i, p := range points {
		within[i] = p.Subtract(low)
	}
	return within
}

func (d *loopsDrawing) circle(group, key string, x, y, size float64, heavy bool) {
	circle := canvas.NewCircle(color.Transparent)
	d.add(group, func(v *graphView, gone bool) {
		circle.FillColor = theme.Color(theme.ColorNameInputBackground)
		circle.StrokeColor, circle.StrokeWidth = fade(tint(theme.ColorNameForeground, 70), gone), 1
		if heavy {
			circle.StrokeColor, circle.StrokeWidth = fade(theme.Color(theme.ColorNameForeground), gone), max(heavyLine*v.zoom, 1.8)
		}
		if key != "" && key == v.hovered {
			circle.StrokeColor, circle.StrokeWidth = theme.Color(theme.ColorNamePrimary), litEdgeWidth
		}
		centred(circle, v.onScreen(x, y), float32(size)*v.zoom)
		circle.Refresh()
	}, circle)
}

func (d *loopsDrawing) icon(group, name string, x, y, size float64, colour fyne.ThemeColorName, from float32) {
	icon := canvas.NewImageFromResource(theme.NewColoredResource(graphIcon(name), colour))
	icon.FillMode = canvas.ImageFillContain
	d.add(group, func(v *graphView, gone bool) {
		was := icon.Translucency
		icon.Hidden = v.zoom < from
		icon.Translucency = 0
		if gone {
			icon.Translucency = faded
		}
		centred(icon, v.onScreen(x, y), float32(size)*v.zoom)
		if icon.Translucency != was {
			icon.Refresh()
		}
	}, icon)
}

func (d *loopsDrawing) health(group string, n contract.RunStatusNode, size float64) {
	dot := canvas.NewCircle(color.Transparent)
	colour, ok := healthColours[n.Status.Health]
	if !ok {
		colour = theme.ColorNamePlaceHolder
	}
	d.add(group, func(v *graphView, gone bool) {
		dot.FillColor, dot.StrokeColor, dot.StrokeWidth = fade(theme.Color(colour), gone), theme.Color(theme.ColorNameBackground), 1.5
		centred(dot, v.onScreen(n.Drawn.X+size*0.35, n.Drawn.Y+size*0.35), max(loopDot*v.zoom, leastDot))
		dot.Refresh()
	}, dot)
}

func (d *loopsDrawing) words(group string, w *contract.RunStatusWords, l *contract.RunStatusLoops, size float64, bold bool, colour fyne.ThemeColorName) {
	if w == nil {
		return
	}
	for i, text := range w.Lines {
		line := canvas.NewText(text, color.Transparent)
		line.TextStyle.Bold = bold
		y := w.Y + float64(i)*l.LineHeight
		d.add(group, func(v *graphView, gone bool) {
			line.Hidden = v.zoom < wordedZoom
			to, shown := float32(size)*v.zoom, fade(theme.Color(colour), gone)
			if line.TextSize != to || line.Color != shown {
				line.TextSize, line.Color = to, shown
				line.Resize(line.MinSize())
				line.Refresh()
			}
			line.Move(v.onScreen(w.X, y).SubtractXY(line.MinSize().Width/2, line.MinSize().Height/2))
		}, line)
	}
	if w.Icon != nil {
		d.icon(group, w.Icon.Name, w.Icon.X, w.Icon.Y, w.Icon.Size, colour, wordedZoom)
	}
}

func centred(o fyne.CanvasObject, at fyne.Position, size float32) {
	o.Resize(fyne.NewSquareSize(size))
	o.Move(at.SubtractXY(size/2, size/2))
}
