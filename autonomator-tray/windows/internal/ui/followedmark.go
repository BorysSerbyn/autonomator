package ui

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	dimmedMark = 0.25
	dimmedLine = 0.22
	dimmedText = 0.35
	namedFrom  = 12
	landsIn    = 180
)

type palette map[string]color.Color

var tones = map[string]fyne.ThemeColorName{
	"": theme.ColorNameForeground, "second": theme.ColorNamePlaceHolder, "third": theme.ColorNameDisabled, "accent": theme.ColorNamePrimary, "soft": colorNameSoft, "onAccent": theme.ColorNameForegroundOnPrimary,
	"page": theme.ColorNameBackground, "paper": theme.ColorNameOverlayBackground, "none": theme.ColorNameDisabled, "rule": theme.ColorNameSeparator, "hover": theme.ColorNameHover,
	"ok": healthColours["ok"], "attention": healthColours["attention"], "error": healthColours["error"],
}

func coloursNow() palette {
	p := palette{}
	for tone, name := range tones {
		p[tone] = theme.Color(name)
	}
	over := func(share float64) color.Color {
		a, b := seeThrough(p["page"], 1), seeThrough(p[""], 1)
		mix := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*share) }
		return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 255}
	}
	p["line"], p["faint"] = over(0.2), over(0.115)
	return p
}

type followedLook struct {
	*followedPlayer
	at       float64
	moving   bool
	scrolled float64
	lit      *litUp
	colours  palette
}

type litUp struct {
	lines       map[int]bool
	marks, rows map[string]bool
}

func (l *litUp) on(key string) bool { return l == nil || key == "" || l.marks[key] || l.rows[key] }

func (l *litUp) line(i int) bool { return l == nil || l.lines[i] }

func (l followedLook) y(y float64, stays bool) float64 {
	if stays {
		return y + l.scrolled
	}
	return y
}

func (l followedLook) since(key string) float64 {
	if c := l.change(); c != nil {
		if reached, does := c.reach[key]; does {
			return l.at - float64(reached)
		}
	}
	return math.Inf(-1)
}

func (l followedLook) landed(key string) float64 {
	reached, comes := l.comesAt(key)
	switch {
	case !comes:
		return 1
	case l.still && l.at >= float64(reached):
		return 1
	}
	return max(0, min(1, (l.at-float64(reached))/landsIn))
}

func (l followedLook) sinceState(key string) float64 {
	if c := l.change(); c != nil && c.state[key] {
		return l.at - float64(c.Play.Begins)
	}
	return math.Inf(-1)
}

func (l followedLook) fill(key string) (f contract.RunStatusFollowedFill, runs bool) {
	if c := l.change(); c != nil {
		f, runs = c.fills[key]
	}
	return f, runs
}

func (l followedLook) health(m contract.RunStatusFollowedMark) color.Color {
	if was := l.before.marks[m.Key]; was != nil && l.yetToReach(m.Key, l.at) {
		return l.colours[was.Health]
	}
	if m.Health == "" {
		return l.colours["none"]
	}
	return l.colours[m.Health]
}

type followedPaint struct {
	paint func(*painter, contract.RunStatusFollowedMark, followedLook)
	moves func(contract.RunStatusFollowedMark, followedLook) bool
}

func within[N int | float64](since float64, lasts N) bool {
	return since >= 0 && since < float64(lasts)
}

func never(contract.RunStatusFollowedMark, followedLook) bool { return false }

var followedPaints = map[string]followedPaint{
	"state": {paintState, func(m contract.RunStatusFollowedMark, l followedLook) bool {
		return m.Width == m.Height && within(l.sinceState(m.Key), l.now.Pace.Rings)
	}},
	"told": {paintTold, never},
	"evaluator": {paintEvaluator, func(m contract.RunStatusFollowedMark, l followedLook) bool {
		f, runs := l.fill(m.Key)
		return runs && (within(l.at-float64(f.From), float64(f.To-f.From)) || l.quiet() && within(l.at-float64(f.To), float64(f.Fades-f.To)))
	}},
	"status": {paintStatus, func(m contract.RunStatusFollowedMark, l followedLook) bool {
		return within(l.since(m.Key), l.now.Pace.Turns)
	}},
	"app": {paintApp, func(m contract.RunStatusFollowedMark, l followedLook) bool {
		return within(l.since(m.Key), l.now.Pace.Rings)
	}},
	"end": {paintEnd, func(m contract.RunStatusFollowedMark, l followedLook) bool {
		return !l.quiet() && within(l.since(m.Key), l.now.Pace.Glows)
	}},
	"reached": {paintReached, never},
	"box":     {paintBox, never},
}

func radiusOf(m contract.RunStatusFollowedMark) float64 {
	if m.Radius != nil {
		return *m.Radius
	}
	return min(m.Width, m.Height) / 2
}

func outlineOf(m contract.RunStatusFollowedMark) func(more float64) []point {
	return func(more float64) []point {
		return rounded(m.X-m.Width/2-more, m.Y-m.Height/2-more, m.Width+2*more, m.Height+2*more, radiusOf(m)+more)
	}
}

func pulse(p *painter, m contract.RunStatusFollowedMark, l followedLook, share, spread, width float64, c color.Color) {
	if l.moving && share >= 0 && share < 1 {
		p.ring(func(more float64) []point { return disc(m.X, m.Y, m.Width/2+spread*share+more) }, width, c, 1-share)
	}
}

func (p *painter) edge(shape func(more float64) []point, width float64, c color.Color, dash ...float64) {
	if len(dash) == 0 {
		p.ring(shape, width, c, 1)
		return
	}
	p.dashed(closed(shape(0)), width, dash[0], dash[1], c, 1)
}

func edgeOf(m contract.RunStatusFollowedMark) string {
	if m.Dashed {
		return "third"
	}
	return "line"
}

func dashOf(m contract.RunStatusFollowedMark, on, off float64) []float64 {
	if m.Dashed {
		return []float64{on, off}
	}
	return nil
}

func (p *painter) equals(x, y, size float64, c color.Color, alpha float64) {
	for _, at := range []float64{y - size*0.13, y + size*0.13} {
		p.line([]point{{x, at}, {x + size*0.52, at}}, size*0.12, c, alpha)
	}
}

func paintState(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	c := l.colours["none"]
	if since := l.sinceState(m.Key); since >= 0 {
		c = l.colours["accent"]
		if m.Width == m.Height {
			pulse(p, m, l, since/float64(l.now.Pace.Rings), 7, 1.5, c)
		}
	}
	p.shape(outlineOf(m)(0), c, 1)
}

func paintTold(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	fill, edge := l.colours["page"], l.colours["third"]
	if l.got(m.Key, l.at) {
		fill, edge = l.colours["accent"], l.colours["accent"]
	}
	p.shape(outlineOf(m)(0), fill, 1)
	p.ring(outlineOf(m), 1, edge, 1)
}

func paintEvaluator(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	if m.Radius == nil {
		radius := min(m.Height/2, namedFrom)
		m.Radius = &radius
	}
	f, runs := l.fill(m.Key)
	over := runs && l.at >= float64(f.To)
	started := over || runs && l.moving && l.at >= float64(f.From)
	named, accent, strength := m.Height > namedFrom, l.colours["accent"], 1.0
	if l.quiet() {
		if strength = 0.5; over {
			strength = 0
			if l.moving {
				strength = max(0, 1-(l.at-float64(f.To))/max(1, float64(f.Fades-f.To)))
			}
		}
	}
	shape := outlineOf(m)
	p.shape(shape(0), l.colours["paper"], 1)
	if started && (!over || f.New) {
		share, filled := 1.0, 0.75
		switch {
		case !over:
			share, filled = (l.at-float64(f.From))/max(1, float64(f.To-f.From)), 0.6
		case named || l.quiet():
			filled = 0.26
		}
		left, top, right, bottom := m.X-m.Width/2, m.Y-m.Height/2, m.X+m.Width/2, m.Y+m.Height/2
		if m.Down {
			bottom = top + m.Height*share
		} else {
			right = left + m.Width*share
		}
		p.shape(cutTo(shape(0), left, top, right, bottom), accent, filled*strength)
	}
	width := 0.9
	if named {
		width = 1.1
	}
	if started && strength > 0 {
		p.ring(shape, width, accent, strength)
	} else {
		p.edge(shape, width, l.colours[edgeOf(m)], dashOf(m, 3, 2.5)...)
	}
	if over && !f.New {
		size := 13.0
		if !named {
			size = max(9, m.Height*1.7)
		}
		p.equals(m.X+m.Width/2+2.5, m.Y, size, accent, strength)
	}
}

func paintStatus(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	c := l.health(m)
	if m.Dashed {
		edge := l.colours["third"]
		if l.got(m.Key, l.at) {
			edge = l.colours["accent"]
		}
		p.shape(outlineOf(m)(2.6), l.colours["page"], 1)
		p.dashed(closed(outlineOf(m)(2.6)), 1, 2, 2.2, edge, 1)
	}
	p.shape(outlineOf(m)(0), c, 1)
	pulse(p, m, l, l.since(m.Key)/float64(l.now.Pace.Turns), 9, 2, c)
}

func paintApp(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	c, r := l.health(m), m.Width/2
	p.shape(outlineOf(m)(r*0.22), c, 0.16)
	p.shape(outlineOf(m)(0), l.colours["paper"], 1)
	p.edge(outlineOf(m), r*0.14, c, dashOf(m, 4, 3)...)
	pulse(p, m, l, l.since(m.Key)/float64(l.now.Pace.Rings), 16, 3, c)
}

func paintEnd(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	accent, hit := l.colours["accent"], l.got(m.Key, l.at) && !l.quiet()
	if since, glows := l.since(m.Key), float64(l.now.Pace.Glows); hit && l.moving && since < glows {
		p.shape(outlineOf(m)(4), accent, 0.22*(1-since/glows))
	}
	p.shape(outlineOf(m)(0), l.colours["paper"], 1)
	if hit {
		p.ring(outlineOf(m), 1.5, accent, 1)
	} else {
		p.ring(outlineOf(m), 1, l.colours["rule"], 1)
	}
	if f, runs := l.fill(m.Key); runs && !f.New && l.at >= float64(f.To) && !l.quiet() {
		x := m.X - m.Width/2 - 9
		p.shape(disc(x, m.Y, 7.5), l.colours["page"], 1)
		p.equals(x-3.4, m.Y, 13, accent, 1)
	}
}

func paintReached(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	if !l.quiet() && l.got(m.Key, l.at) {
		p.shape(outlineOf(m)(0), l.colours["accent"], 0.16)
	}
}

func paintBox(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	alpha, edge, width := 1.0, m.Outline, 1.2
	if m.Pale {
		alpha = 0.24
	}
	if m.Colour != "" {
		p.shape(outlineOf(m)(0), l.colours[m.Colour], alpha)
	}
	if edge == "" && m.Colour == "paper" {
		edge, width = edgeOf(m), 1
	}
	if edge != "" {
		p.edge(outlineOf(m), width, l.colours[edge], dashOf(m, 3, 2.5)...)
	}
}
