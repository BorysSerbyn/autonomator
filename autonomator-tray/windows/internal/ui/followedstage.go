package ui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/driver/software"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	pointingSlack = 4
	headingReach  = 40
	bendPieces    = 26
	turnPieces    = 5
	cometGlow     = 7.5
	cometHead     = 3.3
	leastLit      = 1.6
	wordsComeAt   = 0.75
)

type pointedAt struct {
	key     string
	hint    contract.RunStatusHint
	press   *contract.RunStatusFollowedAsked
	opens   *contract.RunStatusTarget
	row     *contract.RunStatusFollowedRow
	heading bool
	lit     *litUp
}

type followedStage struct {
	widget.BaseWidget
	movable
	v        *followedView
	scrolled float32
	landsAt  float32
	pointed  *pointedAt
	pointer  *fyne.Position
	slides   map[string]slide
	slidFrom time.Time
	redrawn  bool
	routes   []route
	routedAt float64
	renderer *followedStageRenderer
}

type slide struct{ x, y, width, height float64 }

func (by slide) left(share float64) slide {
	return slide{by.x * share, by.y * share, by.width * share, by.height * share}
}

func (by slide) isSeen() bool {
	return max(math.Abs(by.x), math.Abs(by.y), math.Abs(by.width), math.Abs(by.height)) > 0.5
}

func newFollowedStage(v *followedView) *followedStage {
	s := &followedStage{v: v, movable: movable{zoom: 1}}
	s.renderer = &followedStageRenderer{s: s, under: picture(), lines: picture(), marks: picture(), words: unlaid(), band: canvas.NewRectangle(color.Transparent), bar: canvas.NewRectangle(color.Transparent), card: newPointedCard(), layers: unlaid()}
	s.renderer.all, s.renderer.bar.CornerRadius = container.NewClip(s.renderer.layers), 2
	s.ExtendBaseWidget(s)
	return s
}

func (s *followedStage) roomBelow() float32 {
	return float32(s.v.now.Page.Drawing.Height - s.v.now.Page.Headings)
}

func (s *followedStage) highest() float32 { return max(0, float32(s.v.now.Height)-s.roomBelow()) }

func (s *followedStage) settle() {
	s.scrolled = max(0, min(s.scrolled, s.highest()))
	if !s.moved {
		s.zoom, s.origin = 1, fyne.NewPos(max(0, float32(s.v.now.Page.Drawing.Width-s.v.now.Width)/2), float32(s.v.now.Page.Headings)-s.scrolled)
	}
}

func (s *followedStage) reveal(row contract.RunStatusFollowedSpan) {
	if top, high := float32(row.Y), float32(row.Height); top < s.scrolled || top+high > s.scrolled+s.roomBelow() {
		s.scrolled = top - 6
		s.settle()
	}
}

func (s *followedStage) stayed() float64 { return min(s.v.now.Stays, float64(s.scrolled)) }

type spot struct {
	at            fyne.Position
	width, height float64
}

func (s *followedStage) spots() map[string]spot {
	at, zoom := map[string]spot{}, float64(s.zoom)
	if s.v.now != nil {
		for _, m := range s.v.now.Marks {
			at[m.Key] = spot{s.onScreen(m.X, s.look(false).y(m.Y, m.Stays)), m.Width * zoom, m.Height * zoom}
		}
	}
	return at
}

func (s *followedStage) slideFrom(spots map[string]spot, redrawn bool) {
	slides, moves, zoom := map[string]slide{}, redrawn, float64(s.zoom)
	for _, m := range s.v.now.Marks {
		for _, key := range append([]string{m.Key}, m.Was...) {
			if from, was := spots[key]; was {
				x, y := s.inDrawing(from.at)
				slides[m.Key] = slide{x - m.X, y - s.look(false).y(m.Y, m.Stays), from.width/zoom - m.Width, from.height/zoom - m.Height}
				moves = moves || slides[m.Key].isSeen()
				break
			}
		}
	}
	if moves {
		s.slides, s.slidFrom, s.redrawn = slides, s.v.clock(), redrawn
	}
}

func (s *followedStage) slid() float64 {
	if s.slides == nil {
		return 1
	}
	return min(1, float64(s.v.clock().Sub(s.slidFrom))/float64(inMilliseconds(s.v.now.Pace.Slides)))
}

func (s *followedStage) offset(key string) (off slide, slides bool) {
	off, slides = s.slides[key]
	return off.left(math.Pow(1-s.slid(), 3)), slides
}

func (s *followedStage) isNew(key string) bool {
	_, slides := s.slides[key]
	return s.slides != nil && !slides && (s.redrawn || s.v.now.marks[key] != nil)
}

func (s *followedStage) hides(key string) bool { return s.isNew(key) && s.slid() < wordsComeAt }

func (s *followedStage) cameIn() float64 {
	if s.slides == nil || !s.redrawn {
		return 1
	}
	return max(0, s.slid()*2-1)
}

func (s *followedStage) look(moving bool) followedLook {
	l := followedLook{followedPlayer: &s.v.followedPlayer, at: s.v.elapsed(s.v.clock()), moving: moving, scrolled: s.stayed(), colours: s.v.colours}
	if s.pointed != nil {
		l.lit = s.pointed.lit
	}
	return l
}

func (s *followedStage) route(i int) route {
	if at := s.stayed(); s.routes == nil || s.routedAt != at {
		s.routes, s.routedAt = make([]route, len(s.v.now.Lines)), at
	}
	if s.routes[i].at == nil {
		s.routes[i] = routeOf(pointsOf(s.v.now.Lines[i].Points, s.routedAt))
	}
	return s.routes[i]
}

func pointsOf(points []contract.RunStatusFollowedPoint, scrolled float64) []point {
	held := func(p contract.RunStatusFollowedPoint) float64 {
		if p.Stays {
			return scrolled
		}
		return 0
	}
	at := []point{{points[0].X, points[0].Y + held(points[0])}}
	for i, p := range points[1:] {
		from, to, down := point{points[i].X, points[i].Y}, point{p.X, p.Y}, held(p)
		add := func(is point, by float64) { at = append(at, point{is.x, is.y + by}) }
		if len(p.Bend) == 2 {
			a, b := point{p.Bend[0].X, p.Bend[0].Y}, point{p.Bend[1].X, p.Bend[1].Y}
			for n := 1; n <= bendPieces; n++ {
				t := float64(n) / bendPieces
				add(mixed(mixed(mixed(from, a, t), mixed(a, b, t), t), mixed(mixed(a, b, t), mixed(b, to, t), t), t), held(points[i])+(down-held(points[i]))*t*t*(3-2*t))
			}
			continue
		}
		if p.Turn == 0 || i+2 >= len(points) {
			add(to, down)
			continue
		}
		after := point{points[i+2].X, points[i+2].Y}
		inward, outward := math.Hypot(to.x-from.x, to.y-from.y), math.Hypot(after.x-to.x, after.y-to.y)
		turn := min(p.Turn, inward/2, outward/2)
		if turn < 0.5 {
			add(to, down)
			continue
		}
		start, end := mixed(to, from, turn/inward), mixed(to, after, turn/outward)
		for n := range turnPieces + 1 {
			t := float64(n) / turnPieces
			add(mixed(mixed(start, to, t), mixed(to, end, t), t), down)
		}
	}
	return at
}

func mixed(a, b point, share float64) point {
	return point{a.x + (b.x-a.x)*share, a.y + (b.y-a.y)*share}
}

func (s *followedStage) scrollBy(by float32) {
	was := s.scrolled
	s.scrolled += by
	if s.settle(); was != s.scrolled {
		s.pointed = nil
		s.Refresh()
	}
}

func (s *followedStage) zoomAround(factor float32, p fyne.Position) {
	if s.v.now != nil {
		s.zoomedAround(factor, p)
		s.pointed = nil
		s.Refresh()
	}
}

func (s *followedStage) showWhole() {
	if s.v.now == nil {
		return
	}
	s.pointed = nil
	if s.moved = !s.moved && s.highest() > 0; s.moved {
		s.zoom = min(1, s.roomBelow()/float32(s.v.now.Height))
		s.origin = fyne.NewPos(max(0, (float32(s.v.now.Page.Drawing.Width)-float32(s.v.now.Width)*s.zoom)/2), float32(s.v.now.Page.Headings))
	}
	s.settle()
	s.Refresh()
}

func (s *followedStage) Scrolled(ev *fyne.ScrollEvent) {
	if s.v.now == nil {
		return
	}
	if d, ok := fyne.CurrentApp().Driver().(desktop.Driver); ok && d.CurrentKeyModifiers()&fyne.KeyModifierShortcutDefault != 0 {
		s.zoomAround(float32(math.Pow(zoomStep, float64(ev.Scrolled.DY/wheelNotch))), ev.Position)
		return
	}
	s.pan(ev.Scrolled)
}

func (s *followedStage) Dragged(ev *fyne.DragEvent) {
	if s.v.now != nil {
		s.pan(ev.Dragged)
	}
}

func (s *followedStage) pan(by fyne.Delta) {
	if !s.moved {
		s.scrollBy(-by.DY)
		return
	}
	s.movedBy(by)
	s.pointed = nil
	s.Refresh()
}

func (s *followedStage) DragEnd() {}

func (s *followedStage) under(p fyne.Position) *pointedAt {
	if s.v.now == nil {
		return nil
	}
	if float64(p.Y) < s.v.now.Page.Headings {
		for _, h := range s.v.now.Headings {
			if h.Press != nil && math.Abs(float64(p.X-s.onScreen(h.X, 0).X)) < headingReach {
				return &pointedAt{key: "heading " + h.Title, press: h.Press, heading: true}
			}
		}
		return nil
	}
	x, y := s.inDrawing(p)
	slack, least := float64(pointingSlack/s.zoom), math.Inf(1)
	var on *contract.RunStatusFollowedMark
	for i, m := range s.v.now.Marks {
		wide, high := max(pointingSlack, m.Width/2), max(pointingSlack, m.Height/2)
		if m.Label != "" && wide*high < least && math.Abs(x-m.X) < wide+slack && math.Abs(y-s.look(false).y(m.Y, m.Stays)) < high+slack/2 {
			on, least = &s.v.now.Marks[i], wide*high
		}
	}
	if on != nil {
		return &pointedAt{key: on.Key, hint: on.RunStatusHint, press: on.Press, opens: on.Opens, lit: s.v.now.litBy(on.Joined, append([]string{on.Key}, on.With...), "")}
	}
	for i, r := range s.v.now.Rows {
		if y < r.Y || y >= r.Y+r.Height || x < r.X || x > r.X+r.Width {
			continue
		}
		at := &pointedAt{key: "row " + r.Key, hint: r.RunStatusHint, press: r.Press, row: &s.v.now.Rows[i]}
		if len(r.Joined) > 0 {
			var in []string
			for _, m := range s.v.now.Marks {
				if m.Row == r.Key {
					in = append(in, m.Key)
				}
			}
			at.lit = s.v.now.litBy(r.Joined, in, r.Key)
		}
		return at
	}
	return nil
}

func (d *followedDrawn) litBy(joined []int, marks []string, row string) *litUp {
	l := &litUp{lines: map[int]bool{}, marks: map[string]bool{}, rows: map[string]bool{row: true}}
	for _, i := range joined {
		l.lines[i] = true
		marks = append(marks, d.Lines[i].From, d.Lines[i].To)
	}
	for _, key := range marks {
		if l.marks[key] = true; d.marks[key] != nil && d.marks[key].Row != "" {
			l.rows[d.marks[key].Row] = true
		}
	}
	return l
}

func (s *followedStage) MouseIn(ev *desktop.MouseEvent) { s.MouseMoved(ev) }

func (s *followedStage) MouseMoved(ev *desktop.MouseEvent) {
	s.pointer = &ev.Position
	s.point(s.under(ev.Position))
}

func (s *followedStage) MouseOut() {
	s.pointer = nil
	s.point(nil)
}

func (s *followedStage) pointsAgain() {
	if s.pointed = nil; s.pointer != nil {
		s.pointed = s.under(*s.pointer)
	}
}

func (s *followedStage) point(at *pointedAt) {
	if (at == nil) == (s.pointed == nil) && (at == nil || at.key == s.pointed.key) {
		return
	}
	s.pointed = at
	s.Refresh()
	s.v.legendTurns()
}

func (s *followedStage) Cursor() desktop.Cursor {
	if s.pointed != nil && (s.pointed.press != nil || s.pointed.opens != nil) {
		return desktop.PointerCursor
	}
	return desktop.DefaultCursor
}

func (s *followedStage) Tapped(ev *fyne.PointEvent) {
	at := s.under(ev.Position)
	switch {
	case s.v.closesList() || at == nil:
	case at.press != nil:
		s.v.goes(*at.press)
	case at.opens != nil:
		s.v.open(*at.opens)
	}
}

func (s *followedStage) paintBase(p *painter, l followedLook) {
	for _, f := range s.v.now.Frames {
		p.ring(func(more float64) []point {
			return rounded(f.X-more, f.Y-more, f.Width+2*more, f.Height+2*more, f.Radius+more)
		}, 1, l.colours["rule"], 1)
	}
	if s.pointed != nil && s.pointed.row != nil && s.pointed.press != nil {
		r := *s.pointed.row
		if r.Head > 0 {
			r.Height = r.Head
		}
		p.shape(rounded(r.X, r.Y, r.Width, r.Height, 5), l.colours["hover"], 1)
	}
	for i, line := range s.v.now.Lines {
		lights := l.lit.line(i)
		c, alpha := l.colours["line"], 1.0
		switch {
		case line.Dashed:
			if l.lit != nil {
				alpha = 0.3
			}
			r := s.route(i)
			p.dashed(r, line.Width, 3, 4, l.colours["third"], alpha)
			p.line(arrowhead(r), 1.2, l.colours["third"], alpha)
			continue
		case line.Unseen && (l.lit == nil || !lights):
			continue
		case line.Tone != "":
			if c = l.colours[line.Tone]; line.Faint {
				alpha = 0.5
			}
		case l.lit != nil && lights:
			c, alpha = l.colours[""], 0.75
		case line.Faint:
			c = l.colours["faint"]
		}
		if !lights {
			alpha *= dimmedLine
		}
		p.line(s.route(i).at, line.Width, c, alpha)
	}
	if l.lit != nil {
		p.alpha = dimmedLine
	}
	for _, j := range s.v.now.Joints {
		p.shape(disc(j.X, l.y(j.Y, j.Stays), 1.5), l.colours["line"], 1)
	}
	p.alpha = 1
}

func arrowhead(r route) []point {
	to, from := r.at[len(r.at)-1], r.along(r.length()-4)
	x, y := (to.x-from.x)/4, (to.y-from.y)/4
	return []point{{to.x - 4.5*x + 4*y, to.y - 4.5*y - 4*x}, {to.x + x/2, to.y + y/2}, {to.x - 4.5*x - 4*y, to.y - 4.5*y + 4*x}}
}

func (s *followedStage) paintBrought(p *painter, l followedLook) {
	dim := func(i int) float64 {
		if l.lit.line(i) {
			return 1
		}
		return dimmedLine
	}
	for _, health := range []string{"ok", "attention", "error"} {
		for i, line := range s.v.now.Lines {
			is := line.Health
			if l.news() {
				if arrives, does := l.change().arrives[i]; does && l.at < float64(arrives) {
					is = l.before.brought[[2]string{line.From, line.To}]
				}
			}
			if is == health && !line.Dashed && (!line.Unseen || l.lit != nil && l.lit.lines[i]) {
				p.line(s.route(i).at, max(leastLit, line.Width), l.colours[health], dim(i))
			}
		}
	}
	c := l.change()
	if c == nil || l.quiet() {
		return
	}
	for _, light := range c.Play.Lights {
		arrives := light.To
		if s.v.still {
			arrives = light.From
		}
		if line := s.v.now.Lines[light.Line]; !line.Unseen && l.at >= float64(arrives) && (light.Fades == 0 || l.at < float64(light.Fades)) {
			r, c := s.route(light.Line), lightColour(light, l)
			p.line(r.at, litWidth(line), c, covering(line)*dim(light.Line))
			if line.Dashed {
				p.line(arrowhead(r), 1.2, c, dim(light.Line))
			}
		}
	}
}

func covering(line contract.RunStatusFollowedLine) float64 {
	if line.Health != "" {
		return 1
	}
	return 0.8
}

func litWidth(line contract.RunStatusFollowedLine) float64 { return max(1.7, line.Width*0.8) }

func lightColour(light contract.RunStatusFollowedLight, l followedLook) color.Color {
	if light.Health == "" {
		return l.colours["accent"]
	}
	return l.colours[light.Health]
}

func (s *followedStage) paintMarks(p *painter, l followedLook, under bool) {
	for _, m := range s.v.now.Marks {
		if m.Under == under {
			s.paintMark(p, m, l)
		}
	}
}

func (s *followedStage) paintArrows(p *painter, l followedLook) {
	for _, r := range s.v.now.Rows {
		if r.Arrow == nil || s.hides(r.Key) {
			continue
		}
		if p.alpha = 1; !l.lit.on(r.Key) {
			p.alpha = dimmedText
		}
		x, y := r.Arrow.X, r.Arrow.Y
		at := []point{{x - 2, y - 3.8}, {x + 2.3, y}, {x - 2, y + 3.8}}
		if r.Open {
			at = []point{{x + 3.8, y - 2}, {x, y + 2.3}, {x - 3.8, y - 2}}
		}
		p.line(at, 1.4, l.colours["third"], 1)
	}
	p.alpha = 1
}

func (s *followedStage) paintMark(p *painter, m contract.RunStatusFollowedMark, l followedLook) {
	of := m.Of
	if of == "" {
		of = m.Key
	}
	if p.alpha = 1; !l.lit.on(of) {
		p.alpha = dimmedMark
	}
	off, _ := s.offset(m.Key)
	if s.isNew(m.Key) {
		p.alpha *= max(0, s.slid()*2-1)
	}
	p.alpha *= l.landed(of)
	m.X, m.Y, m.Width, m.Height = m.X+off.x, l.y(m.Y, m.Stays)+off.y, m.Width+off.width, m.Height+off.height
	if is, known := followedPaints[m.Kind]; known {
		is.paint(p, m, l)
	}
	p.alpha = 1
}

type followedStageRenderer struct {
	s              *followedStage
	base           *image.RGBA
	under          *canvas.Image
	lines, marks   *canvas.Image
	lights, moving sprites
	words          *fyne.Container
	texts          []drawnText
	icons          []drawnIcon
	band           *canvas.Rectangle
	headings       []*canvas.Text
	bar            *canvas.Rectangle
	card           *pointedCard
	layers         *fyne.Container
	all            *container.Clip
	built          *followedDrawn
}

type drawnText struct {
	contract.RunStatusFollowedText
	object  *canvas.Text
	upright *canvas.Image
}

type drawnIcon struct {
	contract.RunStatusFollowedIcon
	object *canvas.Image
}

var withoutEmoji = strings.NewReplacer("↗", "➚")

func picture() *canvas.Image {
	return &canvas.Image{FillMode: canvas.ImageFillStretch, ScaleMode: canvas.ImageScaleSmooth}
}

func (s *followedStage) CreateRenderer() fyne.WidgetRenderer { return s.renderer }

func (r *followedStageRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.all} }

func (r *followedStageRenderer) MinSize() fyne.Size { return fyne.NewSize(1, 1) }

func (r *followedStageRenderer) Destroy() {}

func (r *followedStageRenderer) Refresh() { r.Layout(r.s.Size()) }

func (r *followedStageRenderer) build(d *followedDrawn) {
	r.built, r.texts, r.icons, r.words.Objects, r.headings = d, nil, nil, nil, nil
	for _, i := range d.Icons {
		tone := tones[i.Tone]
		object := canvas.NewImageFromResource(theme.NewColoredResource(NamedIcon(i.Name), tone))
		object.FillMode = canvas.ImageFillContain
		r.icons = append(r.icons, drawnIcon{i, object})
		r.words.Objects = append(r.words.Objects, object)
	}
	for _, t := range d.Texts {
		is := drawnText{RunStatusFollowedText: t, object: canvas.NewText(t.Text, color.Transparent)}
		is.object.TextStyle.Bold = t.Bold
		if t.Upright {
			is.upright = picture()
			r.words.Objects = append(r.words.Objects, is.upright)
		} else {
			r.words.Objects = append(r.words.Objects, is.object)
		}
		r.texts = append(r.texts, is)
	}
	objects := []fyne.CanvasObject{r.under, r.lines, &r.lights.shown, r.marks, &r.moving.shown, r.words, r.band}
	for _, h := range d.Headings {
		title, says := canvas.NewText(withoutEmoji.Replace(h.Title), color.Transparent), canvas.NewText(h.Says, color.Transparent)
		title.TextStyle.Bold = true
		title.TextSize, says.TextSize = 12, 11
		r.headings = append(r.headings, title, says)
		objects = append(objects, title, says)
	}
	objects = append(append(objects, r.bar), r.card.objects()...)
	r.layers.Objects = objects
	canvas.Refresh(r.layers)
}

func (r *followedStageRenderer) Layout(size fyne.Size) {
	s := r.s
	if r.all.Hidden = s.v.now == nil || size.Width <= 0 || size.Height <= 0; r.all.Hidden {
		return
	}
	if r.built != s.v.now {
		r.build(s.v.now)
	}
	r.all.Resize(size)
	r.base = r.painted(r.whole(), nil, func(p *painter) { s.paintBase(p, s.look(false)) })
	for _, o := range []*canvas.Image{r.under, r.lines, r.marks} {
		o.Resize(fyne.NewSize(float32(r.base.Rect.Dx())/r.scale(), float32(r.base.Rect.Dy())/r.scale()))
	}
	r.placeHeadings(s.look(false))
	r.placeBar()
	r.placeCard()
	r.turn()
}

func (r *followedStageRenderer) whole() image.Rectangle {
	size, scale := r.s.Size(), r.scale()
	return image.Rect(0, 0, int(math.Ceil(float64(size.Width*scale))), int(math.Ceil(float64(size.Height*scale))))
}

func (r *followedStageRenderer) turn() {
	l := r.s.look(false)
	r.lines.Image = r.painted(r.base.Rect, r.base, func(p *painter) { r.s.paintBrought(p, l) })
	r.slide()
	r.lines.Refresh()
	r.move()
}

func (r *followedStageRenderer) slide() {
	l := r.s.look(false)
	r.lines.Translucency = 1 - r.s.cameIn()
	r.marks.Image = r.painted(r.base.Rect, nil, func(p *painter) {
		r.s.paintMarks(p, l, false)
		r.s.paintArrows(p, l)
	})
	r.marks.Refresh()
	if r.under.Hidden = !r.built.isLayered; !r.under.Hidden {
		r.under.Image = r.painted(r.base.Rect, nil, func(p *painter) { r.s.paintMarks(p, l, true) })
		r.under.Refresh()
	}
	r.placeWords(l)
	r.placeIcons(l)
	canvas.Refresh(r.words)
}

func (r *followedStageRenderer) scale() float32 {
	if c := fyne.CurrentApp().Driver().CanvasForObject(r.s); c != nil {
		return c.Scale()
	}
	return 1
}

func (r *followedStageRenderer) painted(part image.Rectangle, onto *image.RGBA, paint func(*painter)) *image.RGBA {
	scale := float64(r.scale())
	is := image.NewRGBA(image.Rect(0, 0, part.Dx(), part.Dy()))
	if onto != nil {
		draw.Draw(is, is.Rect, onto, part.Min, draw.Src)
	}
	paint(newPainter(is, point{float64(r.s.origin.X)*scale - float64(part.Min.X), float64(r.s.origin.Y)*scale - float64(part.Min.Y)}, float64(r.s.zoom)*scale))
	return is
}

type sprites struct {
	made  []*canvas.Image
	shown fyne.Container
	was   int
}

func (all *sprites) begin() {
	all.was, all.shown.Objects = len(all.shown.Objects), all.shown.Objects[:0]
}

func (all *sprites) add(r *followedStageRenderer, low, high point, paint func(*painter)) {
	scale := float64(r.scale())
	from, to := r.s.onScreen(low.x, low.y), r.s.onScreen(high.x, high.y)
	part := image.Rect(int(math.Floor(float64(from.X)*scale)), int(math.Floor(float64(from.Y)*scale)), int(math.Ceil(float64(to.X)*scale)), int(math.Ceil(float64(to.Y)*scale))).Intersect(r.base.Rect)
	if part.Empty() {
		return
	}
	if len(all.shown.Objects) == len(all.made) {
		all.made = append(all.made, picture())
	}
	o := all.made[len(all.shown.Objects)]
	all.shown.Objects = append(all.shown.Objects, o)
	o.Image = r.painted(part, nil, paint)
	o.Move(fyne.NewPos(float32(float64(part.Min.X)/scale), float32(float64(part.Min.Y)/scale)))
	o.Resize(fyne.NewSize(float32(float64(part.Dx())/scale), float32(float64(part.Dy())/scale)))
	o.Refresh()
}

func (all *sprites) end() {
	if len(all.shown.Objects) != all.was {
		canvas.Refresh(&all.shown)
	}
}

func (r *followedStageRenderer) move() {
	s, l := r.s, r.s.look(true)
	r.lights.begin()
	r.moving.begin()
	if s.v.playing != nil && !s.v.still {
		for _, light := range s.v.playing.Play.Lights {
			if l.at < float64(light.From) || l.at >= float64(light.To) && !(l.quiet() && l.at < float64(light.Fades)) {
				continue
			}
			low, high := bounds(s.route(light.Line).at, cometGlow+1)
			r.lights.add(r, low, high, func(p *painter) { s.paintLight(p, light, l) })
		}
		for _, m := range s.v.now.Marks {
			if is, known := followedPaints[m.Kind]; known && is.moves(m, l) {
				reach, y := 20.0, l.y(m.Y, m.Stays)
				r.moving.add(r, point{m.X - m.Width/2 - reach, y - m.Height/2 - reach}, point{m.X + m.Width/2 + reach, y + m.Height/2 + reach}, func(p *painter) { s.paintMark(p, m, l) })
			}
		}
	}
	r.lights.end()
	r.moving.end()
}

func bounds(at []point, more float64) (low, high point) {
	low, high = at[0], at[0]
	for _, p := range at {
		low, high = lowest(low, p), highest(high, p)
	}
	return point{low.x - more, low.y - more}, point{high.x + more, high.y + more}
}

func (s *followedStage) paintLight(p *painter, light contract.RunStatusFollowedLight, l followedLook) {
	line, r, c := s.v.now.Lines[light.Line], s.route(light.Line), lightColour(light, l)
	share := min(1, (l.at-float64(light.From))/max(1, float64(light.To-light.From)))
	marked, comet := covering(line), 1.0
	if l.quiet() {
		marked, comet = 0.3*min(1, 1-(l.at-float64(light.To))/max(1, float64(light.Fades-light.To))), 0.45
	}
	at := r.along(r.length() * share)
	if !line.Unseen && share > 0 {
		p.line(r.between(0, r.length()*share), litWidth(line), c, marked)
	}
	if share < 1 {
		p.shape(disc(at.x, at.y, cometGlow), c, 0.22*comet)
		p.shape(disc(at.x, at.y, cometHead), c, comet)
	}
}

func (r *followedStageRenderer) placeIcons(l followedLook) {
	for _, i := range r.icons {
		off, _ := r.s.offset(i.Of)
		size := float32(i.Size) * r.s.zoom
		at := r.s.onScreen(i.X+off.x, l.y(i.Y, i.Stays)+off.y).SubtractXY(size/2, size/2)
		i.object.Hidden = r.beyond(at, fyne.NewSquareSize(size)) || r.s.hides(i.Of)
		was, shows := i.object.Translucency, l.landed(i.Of)
		if !l.lit.on(i.Of) {
			shows *= dimmedText
		}
		i.object.Translucency = 1 - shows
		i.object.Move(at)
		i.object.Resize(fyne.NewSquareSize(size))
		if was != i.object.Translucency {
			i.object.Refresh()
		}
	}
}

func (r *followedStageRenderer) beyond(at fyne.Position, size fyne.Size) bool {
	area := r.s.Size()
	return at.X > area.Width || at.Y > area.Height || at.X+size.Width < 0 || at.Y+size.Height < 0
}

func (r *followedStageRenderer) placeWords(l followedLook) {
	for _, t := range r.texts {
		off, _ := r.s.offset(t.Of)
		c, says := l.colours[t.Tone], t.Text
		if l.sinceState(t.Of) >= 0 {
			c = l.colours[""]
		}
		if !l.lit.on(t.Of) {
			c = seeThrough(c, dimmedText)
		}
		if in := l.landed(t.Of); in < 1 {
			c = seeThrough(c, in)
		}
		if was, wrote := l.before.written[t.Key]; wrote && t.Key != "" && l.yetToReach(t.Of, l.at) {
			says = was
		}
		says = withoutEmoji.Replace(says)
		size := float32(t.Size) * r.s.zoom
		if t.object.TextSize != size || t.object.Text != says || t.object.Color != c {
			t.object.TextSize, t.object.Text, t.object.Color = size, says, c
			t.object.Resize(t.object.MinSize())
			t.object.Refresh()
			if t.upright != nil {
				t.upright.Image = turnedUp(t.object, r.scale())
				t.upright.Refresh()
			}
		}
		room := t.object.MinSize()
		along := alignedAt(t.Align, room.Width)
		at := r.s.onScreen(t.X+off.x, l.y(t.Y, t.Stays)+off.y)
		hides := r.s.hides(t.Of)
		if t.upright != nil {
			at = at.SubtractXY(room.Height/2, room.Width-along)
			t.upright.Resize(fyne.NewSize(room.Height, room.Width))
			t.upright.Move(at)
			t.upright.Hidden = hides || r.beyond(at, t.upright.Size())
			continue
		}
		at = at.SubtractXY(along, room.Height/2)
		t.object.Move(at)
		t.object.Hidden = hides || r.beyond(at, room)
	}
}

func alignedAt(align string, width float32) float32 {
	switch align {
	case "center":
		return width / 2
	case "right":
		return width
	}
	return 0
}

func turnedUp(t *canvas.Text, scale float32) image.Image {
	c := software.NewTransparentCanvas()
	c.SetPadded(false)
	c.SetScale(scale)
	c.SetContent(t)
	c.Resize(t.MinSize())
	flat := c.Capture()
	size := flat.Bounds().Size()
	up := image.NewNRGBA(image.Rect(0, 0, size.Y, size.X))
	for y := range size.Y {
		for x := range size.X {
			up.Set(y, size.X-1-x, flat.At(x, y))
		}
	}
	return up
}

func (r *followedStageRenderer) placeHeadings(l followedLook) {
	page := r.s.v.now.Page
	r.band.Hidden = len(r.headings) == 0
	r.band.FillColor = l.colours["page"]
	r.band.Resize(fyne.NewSize(float32(page.Drawing.Width), float32(page.Headings)))
	r.band.Refresh()
	for i, h := range r.s.v.now.Headings {
		title, says := r.headings[2*i], r.headings[2*i+1]
		title.Color, says.Color = l.colours[""], l.colours["second"]
		if h.Press != nil {
			title.Color = l.colours["accent"]
		}
		at := fyne.NewPos(r.s.onScreen(h.X, 0).X, 13)
		if page.Headings > 30 {
			at.Y = 14
		}
		for _, t := range []*canvas.Text{title, says} {
			size := t.MinSize()
			t.Resize(size)
			t.Move(at.SubtractXY(size.Width/2, size.Height/2))
			t.Refresh()
			at.Y = 30
		}
	}
}

func (r *followedStageRenderer) placeBar() {
	s := r.s
	if r.bar.Hidden = s.moved || s.highest() <= 1; r.bar.Hidden {
		return
	}
	room := s.roomBelow()
	high := max(24, room*room/float32(s.v.now.Height))
	r.bar.FillColor = seeThrough(s.v.colours["none"], 0.55)
	r.bar.Resize(fyne.NewSize(4, high))
	r.bar.Move(fyne.NewPos(s.Size().Width-6, float32(s.v.now.Page.Headings)+2+(room-high-4)*s.scrolled/s.highest()))
	r.bar.Refresh()
}

func (r *followedStageRenderer) placeCard() {
	at := r.s.pointed
	if at == nil || at.hint.Label == "" {
		r.card.hide()
		return
	}
	says := slices.Clone(at.hint.Says)
	if at.hint.Ran != "" && r.s.v.playing == nil {
		says = append(says, at.hint.Ran)
	}
	r.card.show(at.hint.Label, says, at.hint.Does, *r.s.pointer, r.s.Size())
}
