package ui

import (
	"image"
	"image/color"
	"math"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/math/fixed"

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
	wakeGlyph  = 11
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

func marksOf(l contract.RunStatusLoop) []contract.RunStatusMark {
	if l.You == nil {
		return l.Elements
	}
	return append(slices.Clone(l.Elements), *l.You)
}

func markKey(l contract.RunStatusLoop, m contract.RunStatusMark) string {
	return l.Things[0] + " " + m.Label
}

func drawnLoops(s *contract.RunStatus) *loopsDrawing {
	d, g, l := &loopsDrawing{}, s.Graph, s.Graph.Loops
	nodes := map[string]contract.RunStatusNode{}
	for _, n := range s.Nodes {
		if n.Drawn != nil {
			nodes[n.Key] = n
		}
	}
	groupOf := func(each contract.RunStatusLoop) string {
		if n := nodes[each.Things[0]]; n.Drawn != nil {
			return n.Drawn.Group
		}
		return ""
	}
	for _, o := range l.Outside {
		d.outside(o)
		d.words("", &o.Words, l, l.TextSize, false, theme.ColorNamePlaceHolder)
	}
	for _, each := range l.Each {
		if each.Frame != nil {
			d.frame(groupOf(each), *each.Frame)
		}
	}
	for _, each := range l.Each {
		for _, line := range each.Lines {
			d.line(groupOf(each), line.Points, each.Open && !line.Dotted, line.Arrow, line.Dotted)
		}
		for _, a := range each.Arrows {
			d.line(groupOf(each), a.Points, false, true, false)
		}
	}
	for _, each := range l.Each {
		group := groupOf(each)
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
		for _, m := range each.Elements {
			d.circle(group, markKey(each, m), m.X, m.Y, l.ElementSize, each.Open)
			d.icon(group, m.Icon, m.X, m.Y, l.ElementSize*glyphShare, theme.ColorNameForeground, 0)
			d.words(group, m.Name, l, l.TextSize, false, theme.ColorNameForeground)
			d.words(group, m.Wake, l, l.TextSize, false, theme.ColorNamePlaceHolder)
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
	for x := 0.0; x+o.Depth <= o.Width; x += hatchPitch {
		stripe := canvas.NewLine(color.Transparent)
		hatch, objects = append(hatch, stripe), append(objects, stripe)
	}
	wordsEnd := o.Words.X*2 - o.X
	d.add("", func(v *graphView, _ bool) {
		edge.StrokeColor, edge.StrokeWidth = theme.Color(theme.ColorNameInputBorder), loopLine
		edge.Position1, edge.Position2 = v.onScreen(o.X, o.Y), v.onScreen(o.X+o.Width, o.Y)
		edge.Refresh()
		for i, stripe := range hatch {
			x := o.X + float64(i)*hatchPitch
			stripe.Hidden = x < wordsEnd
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

type pen struct {
	zoom, width float32
	line, head  color.Color
}

func (d *loopsDrawing) line(group string, points []contract.RunStatusPoint, heavy, arrow, dotted bool) {
	if len(points) < 2 {
		return
	}
	pitch := 1.0
	if heavy {
		pitch = heavyHead
	}
	tip, before := points[len(points)-1], points[len(points)-2]
	along := math.Hypot(tip.X-before.X, tip.Y-before.Y)
	dx, dy := (tip.X-before.X)/along, (tip.Y-before.Y)/along
	low, high := tip, tip
	for _, p := range points {
		low = contract.RunStatusPoint{X: min(low.X, p.X), Y: min(low.Y, p.Y)}
		high = contract.RunStatusPoint{X: max(high.X, p.X), Y: max(high.Y, p.Y)}
	}
	low = contract.RunStatusPoint{X: low.X - headWidth, Y: low.Y - headWidth}
	points = slices.Clone(points)
	if arrow {
		cut := min(along, headLength*pitch/2)
		points[len(points)-1] = contract.RunStatusPoint{X: tip.X - dx*cut, Y: tip.Y - dy*cut}
	}
	var held pen
	var drawn *canvas.Raster
	drawn = canvas.NewRaster(func(w, h int) image.Image {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		density := float64(w) / float64(drawn.Size().Width)
		scale := density * float64(held.zoom)
		at := func(x, y float64) fixed.Point26_6 { return rasterx.ToFixedP((x-low.X)*scale, (y-low.Y)*scale) }
		stroke := rasterx.NewDasher(w, h, rasterx.NewScannerGV(w, h, img, img.Bounds()))
		var dashes []float64
		if dotted {
			dashes = []float64{dashLength * scale, dashGap * scale}
		}
		stroke.SetStroke(fixed.Int26_6(float64(held.width)*density*64), 0, rasterx.ButtCap, nil, rasterx.RoundGap, rasterx.Round, dashes, 0)
		stroke.SetColor(held.line)
		stroke.Start(at(points[0].X, points[0].Y))
		for _, p := range points[1:] {
			stroke.Line(at(p.X, p.Y))
		}
		stroke.Stop(false)
		stroke.Draw()
		if arrow {
			long, half := headLength*pitch, headWidth*pitch/2
			head := rasterx.NewFiller(w, h, rasterx.NewScannerGV(w, h, img, img.Bounds()))
			head.SetColor(held.head)
			head.Start(at(tip.X, tip.Y))
			head.Line(at(tip.X-dx*long-dy*half, tip.Y-dy*long+dx*half))
			head.Line(at(tip.X-dx*long+dy*half, tip.Y-dy*long-dx*half))
			head.Stop(true)
			head.Draw()
		}
		return img
	})
	d.add(group, func(v *graphView, gone bool) {
		next := pen{v.zoom, max(loopLine*v.zoom, 1), fade(theme.Color(theme.ColorNameDisabled), gone), fade(theme.Color(theme.ColorNamePlaceHolder), gone)}
		if heavy {
			next.width, next.line = max(heavyLine*v.zoom, 1.8), fade(theme.Color(theme.ColorNameForeground), gone)
			next.head = next.line
		}
		drawn.Move(v.onScreen(low.X, low.Y))
		if next == held {
			return
		}
		held = next
		drawn.Resize(fyne.NewSize(float32(math.Ceil((high.X-low.X+headWidth)*float64(v.zoom))), float32(math.Ceil((high.Y-low.Y+headWidth)*float64(v.zoom)))))
		drawn.Refresh()
	}, drawn)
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
		d.icon(group, w.Icon.Name, w.Icon.X, w.Icon.Y, wakeGlyph, colour, wordedZoom)
	}
}

func centred(o fyne.CanvasObject, at fyne.Position, size float32) {
	o.Resize(fyne.NewSquareSize(size))
	o.Move(at.SubtractXY(size/2, size/2))
}
