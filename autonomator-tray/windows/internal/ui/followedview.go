package ui

import (
	"encoding/json"
	"image/color"
	"slices"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	followedLeast = 340
	zoomBeside    = 112
)

var PrefersStillness = func() bool { return false }

type followedPlace struct {
	asked    contract.RunStatusFollowedAsked
	scrolled float32
}

type followedView struct {
	widget.BaseWidget
	followedPlayer
	clock       func() time.Time
	open        func(contract.RunStatusTarget)
	turnsPage   func()
	tells       func(question []byte)
	told        *contract.RunStatusFollowedAsked
	toTell      *contract.RunStatusFollowedAsked
	answered    bool
	room        fyne.Size
	past, ahead []followedPlace
	colours     palette
	animation   *fyne.Animation
	turnedTo    int
	landing     bool
	stage       *followedStage
	legend      *fyne.Container
	rows        []*followedLegendRow
	changes     *followedChanges
	zooming     *fyne.Container
	behindZoom  *canvas.Rectangle
	content     *fyne.Container
}

func newFollowedView(open func(contract.RunStatusTarget), turnsPage func(), zooming fyne.CanvasObject) *followedView {
	v := &followedView{clock: time.Now, open: open, turnsPage: turnsPage, legend: unlaid(), behindZoom: canvas.NewRectangle(color.Transparent)}
	v.behindZoom.CornerRadius, v.zooming = 8, container.NewStack(v.behindZoom, zooming)
	v.followedPlayer = followedPlayer{still: PrefersStillness(), ask: v.asksFor}
	v.stage, v.changes = newFollowedStage(v), newFollowedChanges(v)
	v.content = unlaid(v.stage, v.legend, v.changes.line, v.zooming, v.changes.list)
	v.ExtendBaseWidget(v)
	return v
}

func (v *followedView) MinSize() fyne.Size { return fyne.NewSize(followedLeast, 200) }

func (v *followedView) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(v.content)
}

func (v *followedView) Resize(size fyne.Size) {
	v.BaseWidget.Resize(size)
	v.fits(size)
}

func (v *followedView) fits(size fyne.Size) {
	if size != v.room && size.Width > 0 && size.Height > 0 {
		v.room = size
		v.asksFor(v.question)
	}
}

func (v *followedView) watched(tells func(question []byte)) {
	v.tells, v.told, v.answered = tells, nil, true
	v.asksFor(v.question)
}

func (v *followedView) asksFor(next contract.RunStatusFollowedAsked) {
	next.Width, next.Height = max(followedLeast, int(v.room.Width)), int(v.room.Height)
	v.toTell = &next
	v.tellsNext()
}

func (v *followedView) tellsNext() {
	if v.tells == nil || v.toTell == nil || !v.answered || v.toTell.Height == 0 {
		return
	}
	next := v.toTell
	v.toTell = nil
	if v.told != nil && sameQuestion(*v.told, *next) && v.told.Width == next.Width && v.told.Height == next.Height {
		return
	}
	line, _ := json.Marshal(next)
	v.told, v.answered = next, false
	v.tells(line)
}

func sameQuestion(a, b contract.RunStatusFollowedAsked) bool {
	return a.Graph == b.Graph && a.Change == b.Change && slices.Equal(a.Open, b.Open)
}

func (v *followedView) show(s *contract.RunStatus) {
	if s == nil || s.Graph.Followed == nil {
		v.now, v.playing, v.passing, v.waiting, v.answered = nil, nil, nil, nil, true
		v.Refresh()
		return
	}
	answers := s.Graph.Followed
	if v.told == nil || !sameQuestion(answers.Asked, *v.told) {
		return
	}
	v.answered = true
	stands := v.toTell == nil || sameQuestion(*v.toTell, *v.told)
	v.tellsNext()
	if stands {
		v.draws(followedIn(answers))
	}
}

func (v *followedView) draws(d *followedDrawn) {
	was, spots := v.now, v.stage.spots()
	v.comes(d, v.clock())
	v.colours, v.stage.routes = coloursNow(), nil
	elsewhere := was != nil && was.Asked.Graph != d.Asked.Graph
	redrawn := elsewhere || was != nil && !d.sameRows(was)
	if elsewhere {
		v.stage.scrolled, v.stage.landsAt = v.stage.landsAt, 0
	}
	v.stage.settle()
	if redrawn && d.Reveal != nil {
		v.stage.reveal(*d.Reveal)
	}
	if was != nil && !v.still && (redrawn || was.Asked.Width == d.Asked.Width && was.Asked.Height == d.Asked.Height) {
		v.stage.slideFrom(spots, redrawn)
	}
	v.stage.pointsAgain()
	v.places()
	v.animate()
}

func (v *followedView) repaint() {
	if v.now != nil {
		v.colours, v.stage.renderer.built = coloursNow(), nil
		v.places()
	}
}

func (v *followedView) places() {
	place := func(o fyne.CanvasObject, f contract.RunStatusFrame) {
		o.Move(fyne.NewPos(float32(f.X), float32(f.Y)))
		o.Resize(fyne.NewSize(float32(f.Width), float32(f.Height)))
	}
	place(v.stage, v.now.Page.Drawing)
	place(v.legend, v.now.Page.Legend)
	v.turnedTo = v.turned(v.clock())
	v.legendOf()
	v.changes.build()
	if v.behindZoom.FillColor = color.Transparent; v.now.Page.Listed {
		v.behindZoom.FillColor = v.colours["paper"]
	}
	v.legend.Hidden, v.zooming.Hidden = v.now.Page.Legend.Height == 0, v.now.Page.Changes.Height == 0
	size, above := v.zooming.MinSize(), float32(8)
	if !v.now.Page.Listed {
		above = (float32(v.now.Page.Changes.Height) - size.Height) / 2
	}
	v.zooming.Resize(size)
	v.zooming.Move(fyne.NewPos(float32(v.now.Page.Drawing.X+v.now.Page.Drawing.Width)-size.Width-6, v.room.Height-size.Height-above))
	v.Refresh()
	v.stage.Refresh()
}

func (v *followedView) goes(next contract.RunStatusFollowedAsked) {
	if next.Graph != v.question.Graph {
		v.past, v.ahead = append(v.past, v.place()), nil
	}
	v.lands(followedPlace{asked: next})
}

func (v *followedView) place() followedPlace { return followedPlace{v.question, v.stage.scrolled} }

func (v *followedView) lands(at followedPlace) {
	v.stage.landsAt, v.stage.moved = at.scrolled, false
	v.asks(at.asked)
	v.turnsPage()
}

func (v *followedView) CanStep(back bool) bool {
	if back {
		return len(v.past) > 0
	}
	return len(v.ahead) > 0
}

func (v *followedView) Step(back bool) {
	from, to := &v.ahead, &v.past
	if back {
		from, to = to, from
	}
	at := (*from)[len(*from)-1]
	*from, *to = (*from)[:len(*from)-1], append(*to, v.place())
	v.lands(at)
}

func (v *followedView) closesList() bool { return v.changes.opened && v.changes.turn() }

func (v *followedView) left() {
	if v.animation != nil {
		v.animation.Stop()
		v.animation = nil
	}
}

func (v *followedView) animate() {
	if v.animation != nil || !v.busy() && v.stage.slides == nil {
		return
	}
	v.animation = fyne.NewAnimation(time.Second, func(float32) { v.tick() })
	v.animation.RepeatCount = fyne.AnimationRepeatForever
	v.animation.Start()
}

func (v *followedView) tick() {
	if v.now == nil || v.stage.renderer.base == nil {
		v.left()
		return
	}
	at, playing, passing := v.clock(), v.playing, v.passing
	v.advance(at)
	landed := v.stage.slides != nil && v.stage.slid() == 1
	if landed {
		v.stage.slides = nil
	}
	turned, lands := v.turned(at), v.isLanding(at)
	switch {
	case v.playing != playing || v.passing != passing:
		v.changes.build()
		v.legendTurns()
		v.stage.Refresh()
	case turned != v.turnedTo || landed:
		v.legendTurns()
		v.stage.renderer.turn()
	case v.stage.slides != nil || lands || v.landing:
		v.stage.renderer.slide()
		v.stage.renderer.move()
	case !v.still:
		v.stage.renderer.move()
	}
	v.turnedTo, v.landing = turned, lands
	if !v.busy() && v.stage.slides == nil {
		v.left()
	}
}

func (v *followedView) zoomBy(factor float32) {
	size := v.stage.Size()
	v.stage.zoomAround(factor, fyne.NewPos(size.Width/2, size.Height/2))
}

func (v *followedView) showWhole() { v.stage.showWhole() }

const (
	legendHeight = 26
	legendColumn = 40
	legendTitled = 31
	hitSize      = 7
)

type followedLegendRow struct {
	widget.BaseWidget
	v     *followedView
	graph contract.RunStatusFollowedGraph
	as    string
	hit   string
	dim   bool
	under bool
	after bool
	back  *canvas.Rectangle
}

func newFollowedLegendRow(v *followedView) *followedLegendRow {
	r := &followedLegendRow{v: v, back: canvas.NewRectangle(color.Transparent)}
	r.back.CornerRadius = 6
	r.ExtendBaseWidget(r)
	return r
}

func (v *followedView) legendOf() {
	back := canvas.NewRectangle(v.colours["page"])
	size := v.legend.Size()
	back.Resize(size)
	rule := canvas.NewRectangle(v.colours["rule"])
	v.legend.Objects = []fyne.CanvasObject{back, rule}
	for len(v.rows) < len(v.now.Graphs) {
		v.rows = append(v.rows, newFollowedLegendRow(v))
	}
	rows := v.rows[:len(v.now.Graphs)]
	wide := float32(0)
	for i, g := range v.now.Graphs {
		r := rows[i]
		r.graph, r.as, r.hit, r.dim, r.after = g, v.now.Page.As, "", false, i > 0
		r.Refresh()
		wide += r.MinSize().Width
		v.legend.Objects = append(v.legend.Objects, r)
	}
	if v.now.Page.As == "column" {
		rule.Resize(fyne.NewSize(1, size.Height))
		rule.Move(fyne.NewPos(size.Width-1, 0))
		title := said(v.now.Title, 11, true, theme.ColorNamePlaceHolder)
		title.Resize(title.MinSize())
		title.Move(fyne.NewPos(16, 11))
		v.legend.Objects = append(v.legend.Objects, title)
		for i, r := range rows {
			r.Move(fyne.NewPos(8, legendTitled+float32(i)*legendColumn))
			r.Resize(fyne.NewSize(size.Width-16, legendColumn))
		}
	} else {
		rule.Resize(fyne.NewSize(size.Width, 1))
		rule.Move(fyne.NewPos(0, size.Height-1))
		gap, at := (size.Width-12-wide)/float32(len(rows)-1), float32(6)
		switch v.now.Page.As {
		case "names":
			gap = min(1, gap)
		case "path":
			gap, at = 0, 14
		}
		for _, r := range rows {
			r.Resize(fyne.NewSize(r.MinSize().Width, legendHeight))
			r.Move(fyne.NewPos(at, 5))
			at += r.MinSize().Width + gap
		}
	}
	v.legendTurns()
}

func (v *followedView) legendTurns() {
	l := v.stage.look(false)
	var hits map[string]contract.RunStatusFollowedArrival
	if c := v.change(); c != nil && !v.quiet() {
		hits = c.graphs
	}
	if v.passing != nil {
		hits = cameInto(v.passing.Graphs)
	}
	for _, o := range v.legend.Objects {
		r, is := o.(*followedLegendRow)
		if !is {
			continue
		}
		word := r.graph.Word
		graph, hit := v.now.legend[word], ""
		if came, does := hits[word]; does {
			switch {
			case v.passing == nil && l.at < float64(came.At):
				if was, had := v.before.legend[word]; had && v.news() {
					graph = was
				}
			case came.Same:
				hit = "same"
			default:
				hit = "reached"
			}
		}
		graph.Here = r.graph.Here
		dim := word != "" && v.stage.pointed != nil && v.stage.pointed.hint.Leads != nil && !slices.Contains(v.stage.pointed.hint.Leads, word)
		if graph.Says != r.graph.Says || graph.Health != r.graph.Health || hit != r.hit || dim != r.dim {
			r.graph, r.hit, r.dim = graph, hit, dim
			r.Refresh()
		}
	}
}

func (r *followedLegendRow) isWhereItEnds() bool { return r.as == "path" && r.graph.Here }

func (r *followedLegendRow) Tapped(*fyne.PointEvent) {
	r.v.closesList()
	if !r.isWhereItEnds() {
		r.v.goes(r.graph.Press)
	}
}

func (r *followedLegendRow) Cursor() desktop.Cursor {
	if r.isWhereItEnds() {
		return desktop.DefaultCursor
	}
	return desktop.PointerCursor
}

func (r *followedLegendRow) MouseIn(*desktop.MouseEvent) { r.over(true) }

func (r *followedLegendRow) MouseMoved(*desktop.MouseEvent) {}

func (r *followedLegendRow) MouseOut() { r.over(false) }

func (r *followedLegendRow) over(under bool) {
	r.under = under
	r.Refresh()
}

func (r *followedLegendRow) CreateRenderer() fyne.WidgetRenderer {
	inside := unlaid()
	return &followedLegendRenderer{WidgetRenderer: widget.NewSimpleRenderer(container.NewStack(r.back, inside)), r: r, inside: inside}
}

type followedLegendRenderer struct {
	fyne.WidgetRenderer
	r      *followedLegendRow
	inside *fyne.Container
}

func (w *followedLegendRenderer) MinSize() fyne.Size {
	if w.r.as == "column" {
		return fyne.NewSize(100, legendColumn)
	}
	return fyne.NewSize(w.draw(0), legendHeight)
}

func (w *followedLegendRenderer) Layout(size fyne.Size) {
	w.WidgetRenderer.Layout(size)
	w.draw(size.Width)
}

func (w *followedLegendRenderer) Refresh() {
	w.draw(w.r.Size().Width)
	w.r.back.Refresh()
	w.inside.Refresh()
}

func (w *followedLegendRenderer) draw(width float32) (wide float32) {
	r, c := w.r, w.r.v.colours
	w.inside.Objects = nil
	alpha := 1.0
	if r.dim {
		alpha = 0.3
	}
	switch {
	case r.as == "path":
		r.back.FillColor = color.Transparent
	case r.graph.Here:
		r.back.FillColor = seeThrough(c["accent"], 0.15)
	case r.under:
		r.back.FillColor = c["hover"]
	default:
		r.back.FillColor = color.Transparent
	}
	put := func(o fyne.CanvasObject, x, middle float32, size fyne.Size) float32 {
		o.Resize(size)
		o.Move(fyne.NewPos(x, middle-size.Height/2))
		w.inside.Objects = append(w.inside.Objects, o)
		return x + size.Width
	}
	dot := func(x, middle, size float32, colour color.Color) float32 {
		return put(canvas.NewCircle(seeThrough(colour, alpha)), x, middle, fyne.NewSquareSize(size))
	}
	words := func(text string, size float32, bold bool, tone string, x, middle float32) float32 {
		t := said(text, size, bold, tones[tone])
		t.Color = seeThrough(t.Color, alpha)
		return put(t, x, middle, t.MinSize())
	}
	icon := func(x, middle, size float32) float32 {
		tone := "second"
		if r.graph.Here {
			tone = "accent"
		}
		i := canvas.NewImageFromResource(theme.NewColoredResource(NamedIcon(r.graph.Icon), tones[tone]))
		i.FillMode, i.Translucency = canvas.ImageFillContain, 1-alpha
		return put(i, x, middle, fyne.NewSquareSize(size))
	}
	hit := func(x, middle, size float32) {
		switch r.hit {
		case "reached":
			dot(x, middle, size, c["accent"])
		case "same":
			words("=", 11, true, "accent", x, middle)
		}
	}
	if r.as == "column" {
		icon(10, legendColumn/2, 16)
		words(r.graph.Title, 13, r.graph.Here, "", 36, 13)
		at := float32(36)
		if r.graph.Health != "" {
			at = dot(at, 28, 8, c[r.graph.Health]) + 5
		}
		words(endTruncated(r.graph.Says, 11, width-at-26), 11, false, "second", at, 28)
		hit(width-22, legendColumn/2, 9)
		return width
	}
	at, middle := float32(8), float32(legendHeight)/2
	if r.as == "path" {
		if at = 0; r.after {
			at = words("›", 13, false, "third", at, middle) + 6
		}
		tone := "accent"
		if r.graph.Here {
			tone = ""
		}
		return words(r.graph.Title, 13, r.graph.Here, tone, at, middle) + 6
	}
	if r.as == "icons" {
		at = icon(6, middle, 16) + 4
	} else if r.graph.Health != "" {
		at = dot(at, middle, 8, c[r.graph.Health]) + 4
	}
	if r.as == "names" || r.graph.Here {
		at = words(r.graph.Title, 12, r.graph.Here, "", at, middle) + 4
	}
	hit(at+1, middle, hitSize)
	return at + 9 + 4
}
