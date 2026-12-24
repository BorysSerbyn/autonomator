package looplayout

import (
	"math"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Loop struct {
	Things                          []Thing
	Group                           string
	Sensors, Controllers, Actuators []*Element
	You                             *runstatus.Drawn
	WhyOpen                         string
	Tells                           []*Loop
}

type Thing struct{ Key, Name string }

type Element struct {
	Drawn      runstatus.Drawn
	Does, When string
	Icon       string
	ByItself   bool
	WokenFrom  []*Loop
}

type Drawing struct {
	runstatus.Loops
	Width, Height float64
	At            map[string]Place
}

type Place struct {
	runstatus.Point
	Name runstatus.Words
}

const ThingSize = 44.0

const (
	thingRadius = ThingSize / 2
	markSize    = 22.0
	markRadius  = markSize / 2
	endSize     = 10.0
	arrowGap    = 3.0

	columnWidth  = 100.0
	youWidth     = 46.0
	nameDrop     = 22.0
	longestName  = 130.0
	sideRoom     = 34.0
	framePadding = 8.0
	frameRadius  = 24.0
	framePitch   = ThingSize + nameDrop + framePadding
	frameColumns = 5

	legDrop       = thingRadius + 46.0
	wordsGap      = 6.0
	groundGap     = 24.0
	controlLift   = 26.0
	arrowLift     = 24.0
	outsideDepth  = 16.0
	rowGap        = 26.0
	loopGap       = 16.0
	widestLoopGap = 70.0
	drawingMargin = 14.0
	viewedAcross  = 1.6
	widthStep     = 20.0
)

type placedLoop struct {
	*Loop
	columns, rows    int
	pitch, half      float64
	name, beside     float64
	sensing, closing float64
	left, right, top float64
	words, x         float64
	at               map[*Element]runstatus.Point
	drawn            runstatus.Loop
}

func (p *placedLoop) framed() bool { return len(p.Things) > 1 }

func (p *placedLoop) deep() float64 { return float64(p.rows-1) * framePitch }

func measured(l *Loop) *placedLoop {
	p := &placedLoop{Loop: l, columns: 1, rows: 1, half: thingRadius, at: map[*Element]runstatus.Point{}}
	for _, n := range l.Things {
		p.name = max(p.name, textWidth(l.nameOf(n), nameSize)*boldWidth)
	}
	p.sensing = float64(len(l.Sensors)) * columnWidth
	p.closing = float64(len(l.Actuators)) * columnWidth
	switch {
	case l.You != nil:
		p.closing += youWidth
	case l.WhyOpen != "":
		p.closing += columnWidth
	}
	if p.framed() {
		p.columns = min(len(l.Things), max(frameColumns, int(math.Ceil(math.Sqrt(viewedAcross*float64(len(l.Things)))))))
		p.rows = (len(l.Things) + p.columns - 1) / p.columns
		p.pitch = max(ThingSize+20, p.name+14)
		p.half = float64(p.columns)*p.pitch/2 + framePadding
		p.clearCorners()
		p.sensing = max(p.sensing, p.half+20)
		if len(l.Actuators) == 0 {
			p.closing += p.half
		}
		p.closing = max(p.closing, p.half) + framePadding
	} else {
		p.beside = max(0, p.name/2-thingRadius-10)
		p.sensing = max(p.sensing+p.beside, p.name/2+wordsGap, thingRadius+sideRoom)
		p.closing = max(p.closing+p.beside, p.name/2+wordsGap+markRadius, thingRadius+sideRoom)
	}
	p.left, p.right, p.top = p.sensing, p.closing, p.edge()
	if n := len(l.Controllers); n > 0 {
		across := float64(n) * columnWidth / 2
		p.left, p.right = max(p.left, across), max(p.right, across)
		p.top += controlLift + markSize + wordsGap + mostLines(l.Controllers)*lineHeight
	}
	p.words = max(mostLines(l.Sensors), mostLines(l.Actuators)) * lineHeight
	return p
}

func (p *placedLoop) clearCorners() {
	var legs []float64
	for i := range p.Sensors {
		legs = append(legs, p.sensing-(float64(i)+0.5)*columnWidth)
	}
	closing := p.closing + framePadding
	if p.You != nil && len(p.Actuators) > 0 {
		legs = append(legs, closing-youWidth/2)
		closing -= youWidth
	}
	for i := range p.Actuators {
		legs = append(legs, closing-(float64(i)+0.5)*columnWidth)
	}
	slices.Sort(legs)
	for _, x := range legs {
		if x > p.half-frameRadius/2 && x < p.half+frameRadius {
			p.half = x + frameRadius/2
		}
	}
}

func (p *placedLoop) edge() float64 {
	if p.framed() {
		return p.deep() + thingRadius + framePadding
	}
	return thingRadius
}

func mostLines(ts []*Element) float64 {
	most := 0
	for _, t := range ts {
		most = max(most, t.lines())
	}
	return float64(most)
}

func Draw(loops []*Loop, outside string) Drawing {
	d := Drawing{At: map[string]Place{}, Loops: runstatus.Loops{ElementSize: markSize, TextSize: textSize, LineHeight: lineHeight, NameSize: nameSize,
		Outside: []runstatus.Outside{}, Each: []runstatus.Loop{}}}
	if len(loops) == 0 {
		return d
	}
	placed := map[*Loop]*placedLoop{}
	for _, l := range loops {
		placed[l] = measured(l)
	}
	rows, width := inRows(joined(loops), placed)
	y := drawingMargin
	for _, row := range rows {
		y = d.row(row, y, width, outside) + rowGap
	}
	d.Width, d.Height = tenth(width+2*drawingMargin), tenth(y-rowGap+drawingMargin)
	return d
}

func joined(loops []*Loop) [][]*Loop {
	before, beside := map[*Loop][]*Loop{}, map[*Loop][]*Loop{}
	arrow := func(from, to *Loop) {
		before[to] = append(before[to], from)
		beside[to], beside[from] = append(beside[to], from), append(beside[from], to)
	}
	for _, l := range loops {
		for _, e := range slices.Concat(l.Sensors, l.Controllers, l.Actuators) {
			for _, from := range e.WokenFrom {
				arrow(from, l)
			}
		}
		for _, to := range l.Tells {
			arrow(l, to)
		}
	}
	var groups [][]*Loop
	taken := map[*Loop]bool{}
	for _, l := range loops {
		if taken[l] {
			continue
		}
		taken[l] = true
		group := []*Loop{l}
		for i := 0; i < len(group); i++ {
			for _, other := range beside[group[i]] {
				if !taken[other] {
					taken[other] = true
					group = append(group, other)
				}
			}
		}
		groups = append(groups, leftToRight(group, before))
	}
	return groups
}

func leftToRight(group []*Loop, before map[*Loop][]*Loop) (ordered []*Loop) {
	for len(group) > 0 {
		next := max(0, slices.IndexFunc(group, func(l *Loop) bool {
			return !slices.ContainsFunc(before[l], func(from *Loop) bool { return slices.Contains(group, from) })
		}))
		ordered, group = append(ordered, group[next]), slices.Delete(group, next, next+1)
	}
	return ordered
}

func inRows(groups [][]*Loop, placed map[*Loop]*placedLoop) (best [][]*placedLoop, width float64) {
	across := func(ls []*placedLoop) float64 {
		w := loopGap * float64(len(ls)-1)
		for _, p := range ls {
			w += p.left + p.right
		}
		return w
	}
	var units [][]*placedLoop
	narrowest, widest := 0.0, 0.0
	for _, group := range groups {
		var unit []*placedLoop
		for _, l := range group {
			unit = append(unit, placed[l])
		}
		units = append(units, unit)
		narrowest, widest = max(narrowest, across(unit)), widest+across(unit)+loopGap
	}
	least := math.Inf(1)
	for w := narrowest; w < widest+widthStep; w += widthStep {
		var rows [][]*placedLoop
		height, broadest := 0.0, 0.0
		for _, unit := range units {
			last := len(rows) - 1
			if last < 0 || across(slices.Concat(rows[last], unit)) > w {
				rows = append(rows, unit)
			} else {
				rows[last] = slices.Concat(rows[last], unit)
			}
		}
		for _, row := range rows {
			height += rowHeight(row) + rowGap
			broadest = max(broadest, across(row))
		}
		if size := max(broadest, height*viewedAcross); size < least {
			best, width, least = rows, broadest, size
		}
	}
	return best, width
}

type loopArrow struct {
	from, to *placedLoop
	wakes    *Element
	lift     float64
}

func arrowsIn(row []*placedLoop) []loopArrow {
	var arrows []loopArrow
	for i, from := range row {
		first, lift := len(arrows), 0.0
		for j, to := range row {
			point := func(wakes *Element) {
				over := max(from.edge(), to.edge())
				for _, between := range row[min(i, j)+1 : max(i, j)] {
					over = max(over, between.top)
				}
				arrows, lift = append(arrows, loopArrow{from: from, to: to, wakes: wakes}), max(lift, over+arrowLift)
			}
			for _, e := range slices.Concat(to.Sensors, to.Controllers, to.Actuators) {
				if slices.Contains(e.WokenFrom, from.Loop) {
					point(e)
				}
			}
			if slices.Contains(from.Tells, to.Loop) {
				point(nil)
			}
		}
		for k := range arrows[first:] {
			arrows[first+k].lift = lift
		}
	}
	return arrows
}

func rowAbove(row []*placedLoop) float64 {
	above := 0.0
	for _, p := range row {
		above = max(above, p.top)
	}
	for _, a := range arrowsIn(row) {
		above = max(above, a.lift)
	}
	return above
}

func rowBelow(row []*placedLoop) float64 {
	words := 2 * lineHeight
	for _, p := range row {
		words = max(words, p.words)
	}
	return legDrop + markRadius + wordsGap + words + groundGap
}

func rowHeight(row []*placedLoop) float64 { return rowAbove(row) + rowBelow(row) + outsideDepth }

type loopRow struct{ things, marks, ground float64 }

func (d *Drawing) row(loops []*placedLoop, y, width float64, outside string) (bottom float64) {
	r := loopRow{things: y + rowAbove(loops)}
	r.marks, r.ground = r.things+legDrop, r.things+rowBelow(loops)
	free, gap, x := width, 0.0, drawingMargin
	for _, p := range loops {
		free -= p.left + p.right
	}
	if n := len(loops); n > 1 {
		gap = min(free/float64(n-1), widestLoopGap)
	}
	for _, p := range loops {
		p.x = x + p.left
		x += p.left + p.right + gap
		p.draw(r, d.At)
	}
	for _, a := range arrowsIn(loops) {
		a.from.drawn.Lines = append(a.from.drawn.Lines, runstatus.Line{Points: a.route(r), To: a.to.Things[0].Key, Arrow: true})
	}
	for _, p := range loops {
		d.Each = append(d.Each, p.drawn)
	}
	d.Outside = append(d.Outside, runstatus.Outside{Y: tenth(r.ground), Width: tenth(width + 2*drawingMargin), Depth: outsideDepth,
		Words: said([]string{outside}, wordsGap+textWidth(outside, textSize)/2, r.ground+outsideDepth/2), Hatch: tenth(2*wordsGap + textWidth(outside, textSize))})
	return r.ground + outsideDepth
}

func (p *placedLoop) draw(r loopRow, at map[string]Place) {
	p.drawn = runstatus.Loop{Group: p.Group, Open: p.WhyOpen != ""}
	for i, n := range p.Things {
		row := i / p.columns
		inRow := min(p.columns, len(p.Things)-row*p.columns)
		x, y := p.x+(float64(i%p.columns)-float64(inRow-1)/2)*p.pitch, r.things-p.deep()+float64(row)*framePitch
		at[n.Key] = Place{Point: point(x, y), Name: said([]string{p.nameOf(n)}, x, y+thingRadius+nameDrop/2)}
		p.drawn.Things = append(p.drawn.Things, n.Key)
	}
	if p.framed() {
		p.drawn.Frame = &runstatus.Frame{X: tenth(p.x - p.half), Y: tenth(r.things - p.edge()), Width: tenth(2 * p.half),
			Height: tenth(p.edge() + thingRadius + nameDrop), Radius: frameRadius}
	}
	for i := range p.Sensors {
		p.drawSensor(p.Sensors[i], p.x-p.sensing+(float64(i)+0.5)*columnWidth, r)
	}
	for i := range p.Controllers {
		p.drawController(p.Controllers[i], float64(i)-float64(len(p.Controllers)-1)/2, r)
	}
	closing := p.x + p.beside
	if p.framed() {
		closing = p.x + p.closing - float64(len(p.Actuators))*columnWidth
		if p.You != nil {
			closing -= youWidth
		}
	}
	for i := range p.Actuators {
		p.drawActuator(p.Actuators[i], closing+(float64(i)+0.5)*columnWidth, r)
	}
	switch {
	case p.You != nil:
		x := max(closing+float64(len(p.Actuators))*columnWidth+youWidth/2, p.x+thingRadius+sideRoom-markRadius, p.x+p.name/2+wordsGap)
		p.line(true, p.leg(x, r.ground-markSize-2*arrowGap, r))
		you := *p.You
		you.X, you.Y = tenth(x), tenth(r.ground-markRadius)
		p.drawn.You = &you
	case p.WhyOpen != "":
		p.drawEnd(p.x+p.closing-columnWidth/2, r)
	}
}

func (p *placedLoop) line(arrow bool, points []runstatus.LinePoint) {
	p.drawn.Lines = append(p.drawn.Lines, runstatus.Line{Points: points, Arrow: arrow, Heavy: p.drawn.Open})
}

func (p *placedLoop) leg(x, end float64, r loopRow) []runstatus.LinePoint {
	if p.framed() && math.Abs(x-p.x) <= p.half {
		return upright(x, r.things+thingRadius+nameDrop, end)
	}
	from := runstatus.Point{X: p.x + math.Copysign(p.half, x-p.x), Y: r.things - p.deep()/2}
	return curved(from, runstatus.Point{X: x, Y: from.Y}, runstatus.Point{X: x, Y: from.Y + 4}, runstatus.Point{X: x, Y: end})
}

func (p *placedLoop) legTo(t *Element, r loopRow) {
	end := r.marks - markRadius
	if t.ByItself {
		end -= arrowGap
	}
	p.line(t.ByItself, p.leg(p.at[t].X, end, r))
}

func (p *placedLoop) mark(t *Element, x, y, firstWord float64) {
	p.at[t] = runstatus.Point{X: x, Y: y}
	m := t.Drawn
	m.X, m.Y = tenth(x), tenth(y)
	m.Name, m.Wake = t.words(x, firstWord)
	p.drawn.Elements = append(p.drawn.Elements, m)
}

func (p *placedLoop) markBelow(t *Element, x float64, r loopRow) (underWords float64) {
	words := r.marks + markRadius + wordsGap
	p.mark(t, x, r.marks, words+lineHeight/2)
	p.legTo(t, r)
	return words + float64(t.lines())*lineHeight + wordsGap
}

func (p *placedLoop) drawSensor(t *Element, x float64, r loopRow) {
	p.line(true, upright(x, r.ground, p.markBelow(t, x, r)))
}

func (p *placedLoop) drawActuator(t *Element, x float64, r loopRow) {
	p.line(true, upright(x, p.markBelow(t, x, r), r.ground-arrowGap/2))
}

func (p *placedLoop) drawController(t *Element, fromMiddle float64, r loopRow) {
	edge := r.things - p.edge()
	x, y := p.x+fromMiddle*columnWidth, edge-controlLift-markRadius
	near := p.x + fromMiddle*thingRadius
	if p.framed() {
		near = max(p.x-p.half+frameRadius, min(p.x+p.half-frameRadius, x))
	}
	p.mark(t, x, y, y-markRadius-wordsGap-(float64(t.lines())-0.5)*lineHeight)
	const apart, bow = 7.0, 4.0
	foot, side, middle := edge, y+markRadius*0.7, (edge+y)/2+wordsGap
	if !p.framed() {
		foot += 2.5
	}
	up := runstatus.Point{X: x - apart - 1.5, Y: side}
	if t.ByItself {
		up.Y += arrowGap
	}
	p.line(t.ByItself, curved(runstatus.Point{X: near - apart, Y: foot}, runstatus.Point{X: near - apart - bow, Y: middle}, runstatus.Point{X: x - apart - bow - 2, Y: middle}, up))
	p.line(false, curved(runstatus.Point{X: x + apart + 1.5, Y: side}, runstatus.Point{X: x + apart + bow + 2, Y: middle}, runstatus.Point{X: near + apart + bow, Y: middle}, runstatus.Point{X: near + apart, Y: foot}))
}

func (p *placedLoop) drawEnd(x float64, r loopRow) {
	y := r.marks - wordsGap
	p.line(false, p.leg(x, y-endSize/2, r))
	why, firstWord := wrapped(p.WhyOpen, textSize, wordsRoom/boldWidth), y+endSize/2+wordsGap+lineHeight/2
	p.drawn.End = &runstatus.End{X: tenth(x), Y: tenth(y), Size: endSize, Words: said(why, x, firstWord)}
	p.drawn.Lines = append(p.drawn.Lines, runstatus.Line{Dotted: true, Points: upright(x, firstWord+float64(len(why))*lineHeight, r.ground)})
}

func (a loopArrow) route(r loopRow) []runstatus.LinePoint {
	const corner = thingRadius * math.Sqrt2 / 2
	lane := r.things - a.lift
	from := runstatus.Point{X: a.from.x + corner, Y: r.things - corner}
	if a.from.framed() {
		from = runstatus.Point{X: a.from.x + a.from.half - frameRadius, Y: r.things - a.from.edge()}
	}
	bends := []runstatus.Point{from, {X: from.X + frameRadius/2, Y: lane}}
	switch {
	case a.wakes != nil:
		mark := a.to.at[a.wakes]
		x := mark.X - 2.5*markRadius
		if a.to.framed() {
			x = min(x, a.to.x-a.to.half-frameRadius/2)
		}
		bends = append(bends, runstatus.Point{X: x, Y: lane}, runstatus.Point{X: x, Y: mark.Y}, runstatus.Point{X: mark.X - markRadius - arrowGap, Y: mark.Y})
	case a.to.framed():
		x := a.to.x - a.to.half + frameRadius
		bends = append(bends, runstatus.Point{X: x, Y: lane}, runstatus.Point{X: x, Y: r.things - a.to.edge() - arrowGap})
	default:
		x := a.to.x - corner
		bends = append(bends, runstatus.Point{X: x, Y: lane}, runstatus.Point{X: x, Y: r.things - corner - arrowGap})
	}
	return rounded(bends)
}
