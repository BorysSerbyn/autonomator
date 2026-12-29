package ui

import (
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	headerHeight   = 40
	narrowWidth    = 517
	roomiestZoom   = 1.15
	openingZoom    = 0.74
	narrowZoom     = 1
	openedZoom     = 0.8
	pointingSlack  = 3
	cometPieces    = 9
	cometLength    = 70.0
	cometFades     = 160.0
	motionReach    = 24
	beatPause      = 100 * time.Millisecond
	columnTextSize = 11.5
	columnSaysSize = 10.5
	rowDimmed      = 0.35
)

var PrefersStillness = func() bool { return false }

type evaluatorsView struct {
	widget.BaseWidget
	movable
	player
	clock    func() time.Time
	open     func(contract.RunStatusTarget)
	press    func(contract.RunStatusPress)
	narrowed func(bool)
	later    func(func())
	listed   func()

	narrow     bool
	below      float32
	reshaping  bool
	size       fyne.Size
	pressed    string
	latest     *latestList
	hoveredKey string
	hoveredRow string
	home       string
	colours    palette
	animation  *fyne.Animation
	turnedTo   int
	drawnAt    time.Time
	renderer   *evaluatorsRenderer
}

func newEvaluatorsView(open func(contract.RunStatusTarget), press func(contract.RunStatusPress), narrowed func(bool), listed func(), later func(func())) *evaluatorsView {
	v := &evaluatorsView{player: player{still: PrefersStillness()}, clock: time.Now, open: open, press: press, narrowed: narrowed, listed: listed, later: later, latest: newLatestList()}
	v.ExtendBaseWidget(v)
	return v
}

func (v *evaluatorsView) show(s *contract.RunStatus) {
	if s == nil || s.Graph.Evaluators == nil {
		v.now, v.playing, v.waiting = nil, nil, nil
		v.Refresh()
		return
	}
	v.home = s.Nodes[0].Key
	v.comes(evaluatorsIn(s), v.clock())
	if _, ok := v.now.mark(v.hoveredKey); !ok {
		v.hoveredKey = ""
	}
	v.listed()
	if v.zoom == 0 || v.reshaping {
		v.reshaping = false
		v.fit(true)
	}
	v.showPressed()
	if v.renderer != nil {
		v.renderer.build()
	}
	v.Refresh()
	v.animate()
}

func (v *evaluatorsView) replayed(key string) {
	v.replay(key, v.clock())
	v.listed()
	v.Refresh()
	v.animate()
}

func (v *evaluatorsView) left() {
	if v.animation != nil {
		v.animation.Stop()
		v.animation = nil
	}
}

func (v *evaluatorsView) beating() bool {
	return !v.still && v.now != nil && slices.ContainsFunc(v.now.marks, func(m evaluatorMark) bool { return m.beats(look{}) })
}

func (v *evaluatorsView) animate() {
	if v.animation != nil || v.playing == nil && !v.beating() {
		return
	}
	v.animation = fyne.NewAnimation(time.Second, func(float32) { v.tick() })
	v.animation.RepeatCount = fyne.AnimationRepeatForever
	v.animation.Start()
}

func (v *evaluatorsView) tick() {
	at := v.clock()
	if v.now == nil || v.playing == nil && !v.beating() {
		v.left()
		return
	}
	if v.playing == nil && at.Sub(v.drawnAt) < beatPause {
		return
	}
	shown, was := v.shown(), v.playing
	v.advance(at)
	if v.shown() != shown {
		v.listed()
	}
	switch {
	case v.playing != was:
		v.Refresh()
		if v.playing == nil && !v.beating() {
			v.left()
		}
	case v.renderer == nil || v.renderer.under == nil:
	case v.turned(at) != v.turnedTo:
		v.renderer.turn()
	case !v.still:
		v.renderer.move()
	}
}

func (v *evaluatorsView) look(moving bool) look {
	at := v.clock()
	l := look{at: v.elapsed(at), moving: moving, still: v.still, hair: 1 / float64(v.zoom), before: v.before, colours: v.colours, home: v.home,
		beat: 0.62 + 0.38*math.Cos(float64(at.UnixMilli()%beatTakes)/beatTakes*2*math.Pi)}
	l.yetToReach = func(when func(change) (int, bool)) bool { return v.yetToReach(l.at, when) }
	if v.playing != nil {
		l.shown = &v.playing.change
		if m, ok := v.now.changes[v.marked]; ok && v.playing.Quiet {
			l.under = &m
		}
		return l
	}
	if m, ok := v.now.changes[v.marked]; ok {
		l.shown = &m
	}
	if v.hoveredKey != "" {
		l.lit = v.now.connected(v.hoveredKey)
	} else if row := v.row(v.hoveredRow); row != nil && row.Press != nil && row.Press.Flag != "open" {
		l.group = row.Group
	}
	return l
}

func (v *evaluatorsView) headWaits(l look) bool {
	return l.yetToReach(func(c change) (int, bool) { at, reached := c.told[v.home]; return at, reached })
}

func (v *evaluatorsView) worded() bool { return float64(v.zoom) >= v.now.WordsFrom }

func (v *evaluatorsView) row(key string) *contract.RunStatusRow {
	i := slices.IndexFunc(v.now.Rows, func(r contract.RunStatusRow) bool { return r.Key == key })
	if i < 0 {
		return nil
	}
	return &v.now.Rows[i]
}

func (v *evaluatorsView) fit(opening bool) {
	if v.now == nil || v.size.Width <= 0 || v.size.Height <= 0 || v.now.width == 0 || v.now.height == 0 {
		return
	}
	side := min(20, max(8, (v.size.Width-float32(v.now.width*v.now.WordsFrom)-1)/2))
	top, below, smallest := float32(headerHeight+4), float32(14), float32(openingZoom)
	if v.narrow {
		below, smallest = 8+v.below, narrowZoom
	}
	across := (v.size.Width - 2*side) / float32(v.now.width)
	if float64(across) < v.now.WordsFrom {
		top = 14
	}
	zoom := min(across, (v.size.Height-top-below)/float32(v.now.height))
	if opening {
		zoom = max(zoom, min(smallest, across))
	}
	v.zoom, v.moved = clampZoom(min(zoom, roomiestZoom)), false
	v.origin = fyne.NewPos(max((v.size.Width-float32(v.now.width)*v.zoom)/2, side), top)
}

func (v *evaluatorsView) showPressed() {
	row := v.row(v.pressed)
	v.pressed = ""
	switch {
	case row == nil:
	case v.narrow && row.Frame != nil:
		v.zoom, v.moved = openedZoom, true
		v.origin = fyne.NewPos(8-float32(row.Frame.X)*v.zoom, headerHeight+8-float32(row.Y)*v.zoom)
	case v.narrow || row.Press == nil || row.Press.Flag != "open":
		v.fit(true)
	}
}

func (v *evaluatorsView) resized(size fyne.Size) {
	if size == v.size || size.Width <= 0 {
		return
	}
	was := v.size
	v.size = size
	if narrow := size.Width < narrowWidth; narrow != v.narrow {
		v.narrow, v.zoom, v.reshaping = narrow, 0, true
		v.later(func() { v.narrowed(narrow) })
	} else if narrow || (size.Height < latestRoom) != (was.Height < latestRoom) {
		v.later(v.listed)
	}
	if !v.moved || v.zoom == 0 {
		v.fit(true)
	}
}

func (v *evaluatorsView) showWhole() {
	if v.now != nil {
		v.fit(false)
		v.moved = true
		v.Refresh()
	}
}

func (v *evaluatorsView) zoomBy(factor float32) {
	v.zoomAround(factor, fyne.NewPos(v.size.Width/2, v.size.Height/2))
}

func (v *evaluatorsView) zoomAround(factor float32, p fyne.Position) {
	if v.now != nil {
		v.zoomedAround(factor, p)
		v.Refresh()
	}
}

func (v *evaluatorsView) Scrolled(ev *fyne.ScrollEvent) {
	v.zoomAround(float32(math.Pow(zoomStep, float64(ev.Scrolled.DY/wheelNotch))), ev.Position)
}

func (v *evaluatorsView) Dragged(ev *fyne.DragEvent) {
	v.movedBy(ev.Dragged)
	v.Refresh()
}

func (v *evaluatorsView) DragEnd() {}

func (v *evaluatorsView) at(p fyne.Position) (key, row string) {
	if v.now == nil || v.zoom == 0 {
		return "", ""
	}
	x, y := v.inDrawing(p)
	nearest := pointingSlack / float64(v.zoom)
	for _, m := range v.now.marks {
		left, right := m.X-m.Width/2, m.X+m.Width/2
		if m.Words != nil && v.worded() && m.Words.Align != "center" {
			long := float64(textSize(*m.Words).Width)
			from := m.Words.X - float64(alignedAt(*m.Words, float32(long)))
			left, right = min(left, from), max(right, from+long)
		}
		d := math.Hypot(max(0, left-x, x-right), max(0, math.Abs(y-m.Y)-m.Height/2))
		if d < nearest || d == nearest && key == "" {
			key, nearest = m.Key, d
		}
	}
	for _, r := range v.now.Rows {
		if x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
			row = r.Key
		}
	}
	return key, row
}

func (v *evaluatorsView) MouseIn(ev *desktop.MouseEvent) { v.MouseMoved(ev) }

func (v *evaluatorsView) MouseMoved(ev *desktop.MouseEvent) { v.hover(v.at(ev.Position)) }

func (v *evaluatorsView) MouseOut() { v.hover("", "") }

func (v *evaluatorsView) hover(key, row string) {
	if key != v.hoveredKey || row != v.hoveredRow {
		v.hoveredKey, v.hoveredRow = key, row
		v.Refresh()
	}
}

func (v *evaluatorsView) Cursor() desktop.Cursor {
	if v.now == nil {
		return desktop.DefaultCursor
	}
	m, on := v.now.mark(v.hoveredKey)
	if row := v.row(v.hoveredRow); on && m.opens != nil || !on && row != nil && row.Press != nil {
		return desktop.PointerCursor
	}
	return desktop.DefaultCursor
}

func (v *evaluatorsView) Tapped(ev *fyne.PointEvent) {
	key, over := v.at(ev.Position)
	if v.now == nil {
		return
	}
	m, on := v.now.mark(key)
	if on && m.opens != nil {
		v.open(*m.opens)
		return
	}
	row := v.row(over)
	if row == nil || row.Press == nil || on && (m.Words != nil || row.Frame != nil || m.summary != "") {
		return
	}
	v.pressed, v.hoveredKey, v.hoveredRow = row.Key, "", ""
	v.press(*row.Press)
}

func (v *evaluatorsView) MinSize() fyne.Size { return fyne.NewSize(200, 200) }

type evaluatorsRenderer struct {
	v       *evaluatorsView
	under   *image.RGBA
	still   *canvas.Image
	moving  []*canvas.Image
	motion  *fyne.Container
	words   []drawnWords
	icons   []drawnIcon
	inside  *fyne.Container
	header  *canvas.Rectangle
	rule    *canvas.Rectangle
	columns []*canvas.Text
	card    *pointedCard
}

type drawnWords struct {
	contract.RunStatusText
	object *canvas.Text
	shows  func(worded bool) bool
	colour func(l look) color.Color
	dimmed func(l look) float64
	mark   string
}

type drawnIcon struct {
	contract.RunStatusIcon
	object *canvas.Image
	shows  func(worded bool) bool
	dimmed func(l look) float64
}

func (v *evaluatorsView) CreateRenderer() fyne.WidgetRenderer {
	r := &evaluatorsRenderer{v: v, still: &canvas.Image{FillMode: canvas.ImageFillStretch, ScaleMode: canvas.ImageScaleSmooth}, motion: unlaid(), inside: unlaid(), header: canvas.NewRectangle(color.Transparent), rule: canvas.NewRectangle(color.Transparent), card: newPointedCard()}
	v.renderer = r
	r.build()
	return r
}

func textSize(t contract.RunStatusText) fyne.Size {
	return fyne.MeasureText(t.Text, float32(t.Size), fyne.TextStyle{Bold: t.Bold})
}

func (r *evaluatorsRenderer) build() {
	r.words, r.icons, r.inside.Objects, r.columns = nil, nil, nil, nil
	if r.v.now == nil {
		return
	}
	always := func(bool) bool { return true }
	worded := func(worded bool) bool { return worded }
	unworded := func(worded bool) bool { return !worded }
	icon := func(i contract.RunStatusIcon, colour fyne.ThemeColorName, shows func(bool) bool, dimmed func(look) float64) {
		image := canvas.NewImageFromResource(theme.NewColoredResource(graphIcon(i.Name), colour))
		image.FillMode = canvas.ImageFillContain
		r.icons = append(r.icons, drawnIcon{i, image, shows, dimmed})
		r.inside.Objects = append(r.inside.Objects, image)
	}
	words := func(t contract.RunStatusText, mark string, shows func(bool) bool, colour func(look) color.Color, dimmed func(look) float64) {
		text := canvas.NewText(t.Text, color.Transparent)
		text.TextStyle.Bold = t.Bold
		r.words = append(r.words, drawnWords{t, text, shows, colour, dimmed, mark})
		r.inside.Objects = append(r.inside.Objects, text)
	}
	title := func(t contract.RunStatusTitle, dimmed func(look) float64) {
		draw := func(t contract.RunStatusTitle, icons, texts func(bool) bool) {
			if t.Icon != nil {
				icon(*t.Icon, theme.ColorNamePlaceHolder, icons, dimmed)
			}
			for _, w := range t.Words {
				words(w, "", texts, func(l look) color.Color {
					if w.Faint {
						return l.colours.second
					}
					return l.colours.label
				}, dimmed)
			}
		}
		if t.Away == nil {
			draw(t, always, worded)
			return
		}
		draw(t, worded, worded)
		draw(*t.Away, unworded, unworded)
	}
	for _, row := range r.v.now.Rows {
		title(row.Title, func(l look) float64 {
			if l.group != "" && row.Group != l.group {
				return rowDimmed
			}
			return 1
		})
	}
	title(r.v.now.Head, func(l look) float64 {
		if r.v.headWaits(l) {
			return 0
		}
		return 1
	})
	title(r.v.before.Head, func(l look) float64 {
		if r.v.headWaits(l) {
			return 1
		}
		return 0
	})
	for _, m := range r.v.now.marks {
		dimmed := func(l look) float64 { return l.dimmed(m.Key, m.Group) }
		if m.Words != nil {
			words(*m.Words, m.Key, worded, func(l look) color.Color { return m.written(m, l) }, dimmed)
		}
		if m.Key == r.v.home {
			icon(contract.RunStatusIcon{Name: m.icon, X: m.X, Y: m.Y, Size: m.Width * homeShare}, theme.ColorNameForeground, always, dimmed)
		}
	}
	for _, c := range r.v.now.Columns {
		says := canvas.NewText(c.Says, color.Transparent)
		name := canvas.NewText(c.Title, color.Transparent)
		name.TextStyle.Bold = true
		name.TextSize, says.TextSize = columnTextSize, columnSaysSize
		r.columns = append(r.columns, name, says)
	}
}

func (r *evaluatorsRenderer) Objects() []fyne.CanvasObject {
	objects := []fyne.CanvasObject{r.still, r.motion, r.inside, r.header, r.rule}
	for _, c := range r.columns {
		objects = append(objects, c)
	}
	return append(objects, r.card.objects()...)
}

func (r *evaluatorsRenderer) MinSize() fyne.Size { return r.v.MinSize() }

func (r *evaluatorsRenderer) Destroy() {}

func (r *evaluatorsRenderer) Refresh() { r.Layout(r.v.Size()) }

func (r *evaluatorsRenderer) Layout(size fyne.Size) {
	v := r.v
	v.resized(size)
	drawn := v.now != nil && v.zoom > 0 && size.Width > 0 && size.Height > 0
	r.still.Hidden, r.motion.Hidden, r.inside.Hidden = !drawn, !drawn, !drawn
	for _, o := range append([]fyne.CanvasObject{r.header, r.rule}, r.columnObjects()...) {
		if !drawn {
			o.Hide()
		}
	}
	if !drawn {
		r.card.hide()
		return
	}
	v.colours = coloursNow()
	scale := r.scale()
	l := v.look(false)
	r.under = r.painted(image.Rect(0, 0, int(math.Ceil(float64(size.Width*scale))), int(math.Ceil(float64(size.Height*scale)))), nil, func(p *painter) { v.paintUnder(p, l) })
	r.still.Resize(fyne.NewSize(float32(r.under.Bounds().Dx())/scale, float32(r.under.Bounds().Dy())/scale))
	r.placeInside(l)
	r.placeColumns(l)
	r.placeCard()
	r.turn()
}

func (r *evaluatorsRenderer) turn() {
	v := r.v
	v.turnedTo = v.turned(v.clock())
	l := v.look(false)
	r.still.Image = r.painted(r.under.Bounds(), r.under, func(p *painter) { v.paintOver(p, l) })
	r.still.Refresh()
	for _, w := range r.words {
		if !w.object.Hidden {
			r.recolour(w, l)
		}
	}
	r.move()
}

func (r *evaluatorsRenderer) columnObjects() (objects []fyne.CanvasObject) {
	for _, c := range r.columns {
		objects = append(objects, c)
	}
	return objects
}

func (r *evaluatorsRenderer) scale() float32 {
	if c := fyne.CurrentApp().Driver().CanvasForObject(r.v); c != nil {
		return c.Scale()
	}
	return 1
}

func (r *evaluatorsRenderer) painted(within image.Rectangle, onto *image.RGBA, paint func(*painter)) *image.RGBA {
	scale := float64(r.scale())
	picture := image.NewRGBA(image.Rect(0, 0, within.Dx(), within.Dy()))
	if onto != nil {
		copy(picture.Pix, onto.Pix)
	}
	paint(newPainter(picture, point{float64(r.v.origin.X)*scale - float64(within.Min.X), float64(r.v.origin.Y)*scale - float64(within.Min.Y)}, float64(r.v.zoom)*scale))
	return picture
}

func (v *evaluatorsView) paintUnder(p *painter, l look) {
	e, c := v.now, l.colours
	hovered := v.row(v.hoveredRow)
	if v.playing == nil && l.lit == nil && hovered != nil && hovered.Press != nil && hovered.Frame == nil {
		p.shape(rounded(hovered.X, hovered.Y+0.5, hovered.Width, hovered.Height-1, 5), c.hover, 1)
	}
	for _, r := range e.Rows {
		if f := r.Frame; f != nil {
			shape := func(more float64) []point {
				return rounded(f.X-more, f.Y-more, f.Width+2*more, f.Height+2*more, f.Radius+more)
			}
			p.shape(shape(0), c.paper, 0.62)
			p.ring(shape, max(1, l.hair), c.faint, 1)
		}
	}
	for i, line := range e.Lines {
		width, colour := max(1.1, l.hair), c.line
		if line.Faint {
			width = max(0.9, l.hair*0.9)
		}
		if line.Faint || l.lit != nil || l.group != "" {
			colour = c.faint
		}
		if !line.Unseen {
			p.line(e.routes[i].at, width, colour, 1)
		}
	}
	for _, j := range e.Joints {
		colour := c.line
		if l.lit != nil {
			colour = c.faint
		}
		p.shape(disc(j.X, j.Y, 1.6), colour, 1)
	}
	for _, r := range e.Rows {
		title := r.Title
		if !v.worded() && title.Away != nil {
			title = *title.Away
		}
		if title.Arrow != nil {
			p.alpha = 1
			if l.group != "" && r.Group != l.group {
				p.alpha = rowDimmed
			}
			p.line(arrowhead(*title.Arrow), 1.5*title.Arrow.Size/7, c.third, 1)
		}
	}
	p.alpha = 1
}

func (v *evaluatorsView) paintOver(p *painter, l look) {
	e := v.now
	if l.lit != nil {
		for _, i := range l.lit.lines {
			if !e.Lines[i].Unseen {
				p.line(e.routes[i].at, max(1.6, l.hair*1.4), l.colours.blue, 1)
			}
		}
	} else {
		v.paintBrought(p, l)
	}
	for _, m := range e.marks {
		if m.beats(l) {
			continue
		}
		p.alpha = l.dimmed(m.Key, m.Group)
		m.paint(p, m, l)
	}
	p.alpha = 1
}

func (v *evaluatorsView) paintBrought(p *painter, l look) {
	e, c := v.now, l.colours
	for i, line := range e.Lines {
		health := line.Health
		if l.yetToReach(func(c change) (int, bool) { at, reached := c.lit[i]; return at, reached }) {
			health = v.before.brought[[2]string{line.From, line.To}]
		}
		alpha := 0.8
		if l.group != "" {
			alpha = 0.25
		}
		if health != "" && !line.Unseen {
			p.line(e.routes[i].at, max(1.6, l.hair*1.3), c.of(health), alpha)
		}
	}
	if l.group != "" {
		return
	}
	for _, went := range []*change{l.under, l.shown} {
		if went == nil {
			continue
		}
		for _, light := range went.Play.Lights {
			at, arrives, alpha := l.at, light.To, 0.5
			if went == l.under {
				at = math.Inf(1)
			}
			if v.still {
				arrives = light.From
			}
			if went.Quiet {
				alpha = 0.3
			}
			if at >= float64(arrives) && !hasFaded(at, light.Fades) {
				p.line(e.routes[light.Line].at, max(1.5, l.hair*1.2), c.brought(light), alpha)
			}
		}
	}
}

func arrowhead(a contract.RunStatusArrow) []point {
	s := a.Size / 7
	if a.Open {
		return []point{{a.X - 3.4*s, a.Y - 1.6*s}, {a.X, a.Y + 1.8*s}, {a.X + 3.4*s, a.Y - 1.6*s}}
	}
	return []point{{a.X - 1.6*s, a.Y - 3.4*s}, {a.X + 1.8*s, a.Y}, {a.X - 1.6*s, a.Y + 3.4*s}}
}

func (r *evaluatorsRenderer) move() {
	v := r.v
	v.drawnAt = v.clock()
	l := v.look(true)
	used := 0
	sprite := func(low, high point, paint func(*painter)) {
		scale := float64(r.scale())
		from, to := v.onScreen(low.x, low.y), v.onScreen(high.x, high.y)
		within := image.Rect(int(math.Floor(float64(from.X)*scale)), int(math.Floor(float64(from.Y)*scale)), int(math.Ceil(float64(to.X)*scale)), int(math.Ceil(float64(to.Y)*scale))).
			Intersect(image.Rect(0, 0, int(float64(v.size.Width)*scale), int(float64(v.size.Height)*scale)))
		if within.Empty() {
			return
		}
		if used == len(r.moving) {
			r.moving = append(r.moving, &canvas.Image{FillMode: canvas.ImageFillStretch, ScaleMode: canvas.ImageScaleSmooth})
		}
		o := r.moving[used]
		used++
		o.Image = r.painted(within, nil, paint)
		o.Move(fyne.NewPos(float32(float64(within.Min.X)/scale), float32(float64(within.Min.Y)/scale)))
		o.Resize(fyne.NewSize(float32(float64(within.Dx())/scale), float32(float64(within.Dy())/scale)))
		o.Refresh()
	}
	if v.playing != nil && !v.still {
		for _, light := range v.playing.Play.Lights {
			if l.at < float64(light.From) || l.at >= float64(light.To)+cometFades {
				continue
			}
			c := cometOn(v.now.routes[light.Line], light, l.at)
			sprite(c.low, c.high, func(p *painter) { c.paint(p, l.colours.brought(light), v.playing.Quiet) })
		}
	}
	for _, m := range v.now.marks {
		if v.still || !m.moves(m, l) {
			continue
		}
		reachX, reachY := m.Width/2+motionReach, m.Height/2+motionReach
		sprite(point{m.X - reachX, m.Y - reachY}, point{m.X + reachX, m.Y + reachY}, func(p *painter) {
			p.alpha = l.dimmed(m.Key, m.Group)
			m.paint(p, m, l)
		})
	}
	was := len(r.motion.Objects)
	r.motion.Objects = r.motion.Objects[:0]
	for _, o := range r.moving[:used] {
		r.motion.Objects = append(r.motion.Objects, o)
	}
	for _, w := range r.words {
		if _, runs := v.playingFill(w.mark); runs {
			r.recolour(w, l)
		}
	}
	if used != was {
		canvas.Refresh(r.motion)
	}
}

func (v *evaluatorsView) playingFill(mark string) (contract.RunStatusFill, bool) {
	if v.playing == nil || mark == "" {
		return contract.RunStatusFill{}, false
	}
	f, runs := v.playing.fills[mark]
	return f, runs
}

type comet struct {
	route      route
	head, tail float64
	gone       float64
	low, high  point
}

func cometOn(r route, light contract.RunStatusLight, at float64) comet {
	p := min(1, (at-float64(light.From))/float64(light.To-light.From))
	eased := 2 * p * p
	if p >= 0.5 {
		eased = 1 - (2-2*p)*(2-2*p)/2
	}
	c := comet{route: r, gone: max(0, (at-float64(light.To))/cometFades), head: eased * r.length()}
	c.tail = min(cometLength, r.length()*0.8) * (1 - c.gone)
	c.low, c.high = point{math.Inf(1), math.Inf(1)}, point{math.Inf(-1), math.Inf(-1)}
	for _, on := range r.between(max(0, c.head-c.tail), c.head) {
		c.low, c.high = point{min(c.low.x, on.x-4), min(c.low.y, on.y-4)}, point{max(c.high.x, on.x+4), max(c.high.y, on.y+4)}
	}
	return c
}

func (c comet) paint(p *painter, colour color.Color, quiet bool) {
	bright, width, head := 1.0, 1.6, 3.0
	if quiet {
		bright, width, head = 0.55, 1.2, 1.9
	}
	for i := range cometPieces {
		from, to := max(0, c.head-c.tail*(1-float64(i)/cometPieces)), max(0, c.head-c.tail*(1-float64(i+1)/cometPieces))
		if to > from {
			p.line(c.route.between(from, to), width+1.3*float64(i)/cometPieces, colour, math.Pow(float64(i+1)/cometPieces, 1.7)*bright*(1-c.gone))
		}
	}
	if c.gone == 0 {
		at := c.route.along(c.head)
		p.shape(disc(at.x, at.y, head), colour, 1)
	}
}

func (r *evaluatorsRenderer) recolour(w drawnWords, l look) {
	if colour := seeThrough(w.colour(l), w.dimmed(l)); w.object.Color != colour {
		w.object.Color = colour
		w.object.Refresh()
	}
}

func (r *evaluatorsRenderer) placeInside(l look) {
	v := r.v
	worded := v.worded()
	area := v.size
	beyond := func(at fyne.Position, size fyne.Size) bool {
		return at.X > area.Width || at.Y > area.Height || at.X+size.Width < 0 || at.Y+size.Height < 0
	}
	for _, i := range r.icons {
		size := float32(i.Size) * v.zoom
		at := v.onScreen(i.X, i.Y).SubtractXY(size/2, size/2)
		i.object.Hidden = !i.shows(worded) || beyond(at, fyne.NewSquareSize(size))
		was := i.object.Translucency
		i.object.Translucency = 1 - i.dimmed(l)
		i.object.Move(at)
		i.object.Resize(fyne.NewSquareSize(size))
		if was != i.object.Translucency {
			i.object.Refresh()
		}
	}
	for _, w := range r.words {
		to := float32(w.Size) * v.zoom
		if w.object.TextSize != to {
			w.object.TextSize = to
			w.object.Resize(w.object.MinSize())
			w.object.Refresh()
		}
		size := w.object.MinSize()
		at := v.onScreen(w.X, w.Y).SubtractXY(alignedAt(w.RunStatusText, size.Width), size.Height/2)
		w.object.Hidden = !w.shows(worded) || beyond(at, size)
		w.object.Move(at)
	}
	canvas.Refresh(r.inside)
}

func (r *evaluatorsRenderer) placeColumns(l look) {
	v := r.v
	covers := v.worded() && v.origin.Y < headerHeight
	r.header.FillColor, r.rule.FillColor = l.colours.background, l.colours.faint
	r.header.Resize(fyne.NewSize(v.size.Width, headerHeight))
	r.rule.Move(fyne.NewPos(0, headerHeight))
	r.rule.Resize(fyne.NewSize(v.size.Width, 1))
	r.header.Hidden, r.rule.Hidden = !covers, !covers
	fits, last := true, float32(math.Inf(-1))
	middles := make([]float32, len(v.now.Columns))
	for i, c := range v.now.Columns {
		middles[i] = v.onScreen(c.X, 0).X
		half := r.columns[2*i+1].MinSize().Width / 2
		fits = fits && middles[i]-half > last+4
		last = middles[i] + half
	}
	for i, middle := range middles {
		name, says := r.columns[2*i], r.columns[2*i+1]
		name.Color, says.Color = l.colours.label, l.colours.second
		name.Hidden, says.Hidden = !v.worded(), !v.worded() || !fits
		at := float32(20)
		if fits {
			at = 13
		}
		name.Resize(name.MinSize())
		says.Resize(says.MinSize())
		name.Move(fyne.NewPos(middle, at).SubtractXY(name.MinSize().Width/2, name.MinSize().Height/2))
		says.Move(fyne.NewPos(middle, 28).SubtractXY(says.MinSize().Width/2, says.MinSize().Height/2))
	}
	r.header.Refresh()
	r.rule.Refresh()
	for _, c := range r.columns {
		c.Refresh()
	}
}

func (r *evaluatorsRenderer) placeCard() {
	v := r.v
	if m, ok := v.now.mark(v.hoveredKey); ok {
		says := m.Says
		if ran := v.ranWords(m); ran != "" {
			says = append(slices.Clone(says), ran)
		}
		from, to := v.onScreen(m.X-m.Width/2, m.Y-m.Height/2), v.onScreen(m.X+m.Width/2, m.Y+m.Height/2)
		var health color.Color
		if m.summary != "" {
			health = v.colours.of(m.status.Health)
		}
		r.card.show(m.Label, m.summary, health, says, fyne.NewPos((from.X+to.X)/2, from.Y), fyne.NewPos((from.X+to.X)/2, to.Y), v.size)
		return
	}
	if row := v.row(v.hoveredRow); row != nil && row.Label != "" {
		at := row.X
		if len(v.now.State) > 0 {
			at = v.now.State[0].X
		}
		r.card.show(row.Label, "", nil, row.Says, v.onScreen(at, row.Y), v.onScreen(at, row.Y+row.Height), v.size)
		return
	}
	r.card.hide()
}

func (v *evaluatorsView) ranWords(m evaluatorMark) string {
	c, ok := v.now.changes[v.marked]
	if !ok || !slices.ContainsFunc(v.now.Each, func(e contract.RunStatusMark) bool { return e.Key == m.Key }) {
		return ""
	}
	switch f, ran := c.fills[m.Key]; {
	case !ran:
		return v.now.Ran.Not
	case f.New:
		return v.now.Ran.New
	}
	return v.now.Ran.Same
}
