package ui

import (
	"encoding/json"
	"image"
	"image/color"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

const (
	mainLoopLeast = 300
	aroundPicture = 4
)

type mainLoopView struct {
	widget.BaseWidget
	clock     func() time.Time
	opens     func()
	tells     func(question []byte)
	told      contract.RunStatusFollowedAsked
	waits     bool
	shown     bool
	room      fyne.Size
	status    *contract.RunStatus
	is        *contract.RunStatusMainLoop
	turn      mainLoopTurning
	animation *fyne.Animation
	stage     *mainLoopStage
	scroll    *container.Scroll
	button    *widget.Button
	behind    *canvas.Rectangle
	symbol    *canvas.Image
	title     *canvas.Text
	content   *fyne.Container
}

func newMainLoopView(opens func()) *mainLoopView {
	v := &mainLoopView{clock: time.Now, opens: opens, behind: canvas.NewRectangle(color.Transparent), symbol: &canvas.Image{}, title: semibold("", 13)}
	v.stage = newMainLoopStage(v)
	v.scroll = container.NewVScroll(v.stage)
	v.behind.CornerRadius = 7
	v.button = widget.NewButtonWithIcon("", nil, v.turnOver)
	v.button.Importance = widget.LowImportance
	v.content = unlaid(v.scroll, v.behind, v.button, v.symbol, v.title)
	v.ExtendBaseWidget(v)
	return v
}

func (v *mainLoopView) MinSize() fyne.Size { return fyne.NewSize(mainLoopLeast, 200) }

func (v *mainLoopView) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(v.content)
}

func (v *mainLoopView) Resize(size fyne.Size) {
	v.BaseWidget.Resize(size)
	v.lays()
	v.fits(size)
}

func (v *mainLoopView) lays() {
	if v.is == nil {
		return
	}
	v.scroll.Resize(fyne.NewSize(v.Size().Width, v.Size().Height-float32(v.is.Foot)))
	v.placesButton()
}

func (v *mainLoopView) placesButton() {
	const high, beside, symbol, between, above = 32, 13, 15, 7, 5
	title, top := v.title.MinSize(), v.Size().Height-float32(v.is.Foot)+above
	wide := 2*beside + symbol + between + title.Width
	left := (v.Size().Width - wide) / 2
	for _, o := range []fyne.CanvasObject{v.behind, v.button} {
		o.Resize(fyne.NewSize(wide, high))
		o.Move(fyne.NewPos(left, top))
	}
	v.symbol.Resize(fyne.NewSquareSize(symbol))
	v.symbol.Move(fyne.NewPos(left+beside, top+(high-symbol)/2.0))
	v.title.Resize(title)
	v.title.Move(fyne.NewPos(left+beside+symbol+between, top+(high-title.Height)/2))
}

func (v *mainLoopView) fits(size fyne.Size) {
	if size.Width > 0 && size.Height > 0 {
		v.room = size
		v.asks()
	}
}

func (v *mainLoopView) watched(tells func(question []byte)) {
	v.tells, v.told, v.waits, v.shown = tells, contract.RunStatusFollowedAsked{}, false, true
	v.asks()
}

func (v *mainLoopView) asks() {
	next := contract.RunStatusFollowedAsked{Width: max(mainLoopLeast, int(v.room.Width)), Height: int(v.room.Height)}
	if v.tells == nil || v.waits || v.room.Height == 0 || next.Width == v.told.Width && next.Height == v.told.Height {
		return
	}
	line, _ := json.Marshal(next)
	v.told, v.waits = next, true
	v.tells(line)
}

func (v *mainLoopView) show(s *contract.RunStatus) {
	v.waits = false
	if s == nil || s.Graph.MainLoop == nil {
		v.is = nil
		return
	}
	v.is = s.Graph.MainLoop
	v.lays()
	v.repaint()
	v.asks()
}

func (v *mainLoopView) repaint() {
	if v.is == nil {
		return
	}
	v.stage.picture.colours = v.colours()
	v.behind.FillColor = v.stage.picture.colours["button"]
	v.behind.Refresh()
	v.names()
	v.stage.draws()
}

func (v *mainLoopView) names() {
	other := v.is.Views[1-v.turn.to]
	v.symbol.Resource = NamedIcon(other.Icon)
	v.title.Text, v.title.Color = other.Title, theme.Color(theme.ColorNameForeground)
	v.placesButton()
	v.symbol.Refresh()
	v.title.Refresh()
}

func (v *mainLoopView) Update(s *contract.RunStatus) {
	v.status = s
	v.stage.lights()
}

func (v *mainLoopView) turnOver() {
	if v.is == nil {
		return
	}
	v.turn.to = 1 - v.turn.to
	v.names()
	if PrefersStillness() {
		v.lands()
		v.stage.fadesIn()
		return
	}
	v.turn.last = v.clock()
	if v.animation != nil {
		return
	}
	v.turn.begins()
	v.animation = fyne.NewAnimation(time.Second, func(float32) { v.tick() })
	v.animation.RepeatCount = fyne.AnimationRepeatForever
	v.animation.Start()
}

func (v *mainLoopView) tick() {
	if v.is == nil || v.turn.steps(v.clock(), v.is.Pace) {
		v.lands()
		return
	}
	v.stage.draws()
}

func (v *mainLoopView) left() {
	v.shown = false
	v.lands()
}

func (v *mainLoopView) lands() {
	if v.animation != nil {
		v.animation.Stop()
		v.animation = nil
	}
	v.turn.at = float64(v.turn.to)
	v.stage.draws()
}

type mainLoopTurning struct {
	at, speed, pull float64
	since           float64
	to              int
	last            time.Time
}

func (t *mainLoopTurning) begins() { t.speed, t.pull, t.since = 0, 0, 0 }

func (t *mainLoopTurning) steps(now time.Time, pace contract.RunStatusMainLoopPace) (there bool) {
	took := max(0, min(float64(pace.Longest), float64(now.Sub(t.last))/float64(time.Millisecond)))
	t.last = now
	t.since += took
	full := (pace.Starts + (1-pace.Starts)*min(1, t.since/float64(pace.Ramp))) / float64(pace.Takes)
	if t.to == 0 {
		full = -full
	}
	follows := min(1, took/float64(pace.Smooths))
	t.pull += (full - t.pull) * follows
	t.speed += (t.pull - t.speed) * follows
	t.at += t.speed * took
	there = t.to == 1 && t.at >= 1 || t.to == 0 && t.at <= 0
	t.at = max(0, min(1, t.at))
	return there
}

type mainLoopStage struct {
	widget.BaseWidget
	v       *mainLoopView
	picture mainLoopPicture
	shown   *canvas.Raster
	light   *canvas.Circle
	pulse   *fyne.Animation
	dimmed  float64
	pointer *fyne.Position
	card    *pointedCard
	area    mainLoopArea
	all     *fyne.Container
}

type mainLoopArea struct{ x, y, width, height float64 }

func newMainLoopStage(v *mainLoopView) *mainLoopStage {
	s := &mainLoopStage{v: v, light: canvas.NewCircle(color.Transparent), card: newPointedCard(), dimmed: 1}
	s.shown = canvas.NewRaster(s.paint)
	s.all = unlaid(append([]fyne.CanvasObject{s.light, s.shown}, s.card.objects()...)...)
	s.ExtendBaseWidget(s)
	return s
}

func (s *mainLoopStage) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(s.all) }

func (s *mainLoopStage) MinSize() fyne.Size {
	if s.v.is == nil {
		return fyne.NewSize(1, 1)
	}
	return fyne.NewSize(1, float32(math.Floor(s.picture.now(s.v.is.Height))))
}

func (s *mainLoopStage) Resize(size fyne.Size) {
	s.BaseWidget.Resize(size)
	s.places()
}

func (s *mainLoopStage) draws() {
	if s.v.is == nil {
		return
	}
	s.picture.at = s.v.turn.at
	if s.picture.is != s.v.is {
		s.picture.is, s.picture.scale = s.v.is, 0
		s.area = s.picture.area()
		s.picture.origin = point{s.area.x, s.area.y}
	}
	if s.MinSize().Height != s.Size().Height {
		s.v.scroll.Refresh()
	}
	s.places()
	s.shown.Refresh()
	s.lights()
}

func (s *mainLoopStage) aside() float64 {
	return math.Floor((float64(s.Size().Width) - float64(s.v.is.Asked.Width)) / 2)
}

func (s *mainLoopStage) places() {
	if s.v.is == nil {
		return
	}
	s.shown.Resize(fyne.NewSize(float32(s.area.width), float32(s.area.height)))
	s.shown.Move(fyne.NewPos(float32(s.area.x+s.aside()), float32(s.area.y)))
	l := s.v.is.Light
	s.light.Resize(fyne.NewSquareSize(float32(2 * l.Radius)))
	s.light.Move(fyne.NewPos(float32(l.X-l.Radius+s.aside()), float32(l.Y-l.Radius)))
}

func (s *mainLoopStage) paint(width, height int) image.Image {
	if s.picture.is == nil || width == 0 || height == 0 || s.area.width == 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	return s.picture.paint(width, height, float64(width)/s.area.width)
}

func (m *mainLoopPicture) area() mainLoopArea {
	tipReach := m.is.Tip.Outline
	for _, c := range m.is.Tip.Corners {
		tipReach = max(tipReach, math.Hypot(c.X, c.Y)+m.is.Tip.Outline)
	}
	low, high := point{math.Inf(1), math.Inf(1)}, point{math.Inf(-1), math.Inf(-1)}
	reaches := func(xs, ys []float64, across, down float64) {
		for _, x := range xs {
			low.x, high.x = min(low.x, x-across), max(high.x, x+across)
		}
		for _, y := range ys {
			low.y, high.y = min(low.y, y-down), max(high.y, y+down)
		}
	}
	for _, lines := range [][]contract.RunStatusMainLoopLine{m.is.Tints, m.is.Bands, m.is.Arrows} {
		for _, l := range lines {
			for _, p := range l.Path {
				half := tipReach
				if len(l.Width) > 0 {
					half = max(half, largest(l.Width)/2)
				}
				reaches(p.X, p.Y, half, half)
			}
		}
	}
	for _, s := range m.is.Shapes {
		switch {
		case s.Box != nil:
			reaches(s.Box.X, s.Box.Y, largest(s.Box.Width)/2, largest(s.Box.Height)/2)
		case s.Text != nil:
			size := written(s.Text).MinSize()
			wide := float64(size.Width)
			left, right := wide*largest(s.Text.Align), wide*(1-largest(s.Text.Align))
			reaches(s.Text.X, s.Text.Y, max(left, right), float64(size.Height)/2)
		}
	}
	x, y := math.Floor(low.x-aroundPicture), math.Floor(low.y-aroundPicture)
	return mainLoopArea{x, y, math.Ceil(high.x+aroundPicture) - x, math.Ceil(high.y+aroundPicture) - y}
}

func (s *mainLoopStage) fadesIn() {
	fade := fyne.NewAnimation(inMilliseconds(s.v.is.Pace.Fades), func(share float32) {
		s.shown.Translucency = 1 - float64(share)
		s.shown.Refresh()
	})
	fade.Curve = fyne.AnimationLinear
	fade.Start()
}

func (s *mainLoopStage) lights() {
	if s.v.is == nil {
		return
	}
	seen := s.picture.now(s.v.is.Light.Opacity)
	if pulses := s.v.shown && seen > 0 && s.v.animation == nil && tray.Pulsing(s.v.status, s.v.clock()) && !PrefersStillness(); pulses != (s.pulse != nil) {
		if s.pulse != nil {
			s.pulse.Stop()
			s.pulse, s.dimmed = nil, 1
		} else {
			s.pulse = fyne.NewAnimation(inMilliseconds(s.v.is.Pace.Pulses), func(share float32) {
				s.dimmed = 1 - float64(share)*(1-s.v.is.Pace.Dims)
				s.shines()
			})
			s.pulse.AutoReverse, s.pulse.RepeatCount, s.pulse.Curve = true, fyne.AnimationRepeatForever, fyne.AnimationEaseInOut
			s.pulse.Start()
		}
	}
	s.shines()
	s.points()
}

func (s *mainLoopStage) shines() {
	seen := s.picture.now(s.v.is.Light.Opacity) * s.dimmed
	c := seeThrough(s.picture.colours[string(tray.LightFor(s.v.status, s.v.clock()))], seen)
	if s.light.FillColor != color.Color(c) {
		s.light.FillColor = c
		s.light.Refresh()
	}
}

func (s *mainLoopStage) onLight(p fyne.Position) bool {
	if s.v.is == nil || s.picture.now(s.v.is.Light.Opacity) < 1 {
		return false
	}
	l := s.v.is.Light
	return math.Hypot(float64(p.X)-l.X-s.aside(), float64(p.Y)-l.Y) <= l.Radius
}

func (s *mainLoopStage) points() {
	switch {
	case s.pointer != nil && s.onLight(*s.pointer):
		says := tray.Says(s.v.status, s.v.clock())
		s.card.show(says[0], says[1:], s.v.is.Light.Does, *s.pointer, s.Size())
	case s.card.back.Hidden:
		return
	default:
		s.card.hide()
	}
	canvas.Refresh(s.all)
}

func (s *mainLoopStage) MouseIn(ev *desktop.MouseEvent) { s.MouseMoved(ev) }

func (s *mainLoopStage) MouseMoved(ev *desktop.MouseEvent) {
	s.pointer = &ev.Position
	s.points()
}

func (s *mainLoopStage) MouseOut() {
	s.pointer = nil
	s.points()
}

func (s *mainLoopStage) Cursor() desktop.Cursor {
	if s.pointer != nil && s.onLight(*s.pointer) {
		return desktop.PointerCursor
	}
	return desktop.DefaultCursor
}

func (s *mainLoopStage) Tapped(ev *fyne.PointEvent) {
	if s.onLight(ev.Position) {
		s.v.opens()
	}
}
