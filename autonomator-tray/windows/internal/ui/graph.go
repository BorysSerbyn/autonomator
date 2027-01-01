package ui

import (
	"context"
	"image/color"
	"maps"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

const noticeWidth = 420

type graphDrawing interface {
	fyne.CanvasObject
	show(*contract.RunStatus)
	zoomBy(factor float32)
	showWhole()
	left()
}

type roomDrawing interface {
	graphDrawing
	fits(fyne.Size)
	watched(tells func(question []byte))
	repaint()
	CanStep(back bool) bool
	Step(back bool)
}

type graphSide struct {
	detail string
	shown  map[string]bool
	status *contract.RunStatus
	view   graphDrawing
	legend func(*contract.RunStatus) fyne.CanvasObject
	asks   roomDrawing
}

type Graph struct {
	follow Follow
	stop   context.CancelFunc
	open   func(contract.RunStatusTarget)
	sides  map[string]*graphSide
	wanted *graphSide
	side   *graphSide
	reveal *Reveal
	views  []contract.RunStatusGraphView
	status *contract.RunStatus

	bar     *fyne.Container
	drawing *fyne.Container
	legend  *fyne.Container
	corner  *fyne.Container
	key     *fyne.Container
	notice  *fyne.Container
	content fyne.CanvasObject
	turned  func()
}

func NewGraph(follow Follow, show func(tray.Window), turned func()) *Graph {
	g := &Graph{follow: follow, bar: container.NewHBox(), drawing: container.NewStack(), legend: container.NewVBox(), key: container.NewStack(), notice: container.NewStack(), turned: turned,
		open: func(t contract.RunStatusTarget) { show(tray.Target(t).Window) }, sides: map[string]*graphSide{}}
	g.reveal = NewReveal(Later, func(whole bool) {
		g.side = nil
		if whole {
			g.side = g.wanted
		}
		g.refresh()
	})
	g.corner = container.NewVBox(g.inCorner()...)
	g.content = container.NewStack(g.drawing, container.NewCenter(g.notice), padded(0, 12, 12, 12, container.NewBorder(nil, nil, nil, g.corner, g.key)))
	g.wanted = g.sideOf("graph")
	fyne.CurrentApp().Settings().AddListener(func(fyne.Settings) { g.repaint() })
	return g
}

func (g *Graph) inCorner() []fyne.CanvasObject {
	return []fyne.CanvasObject{layout.NewSpacer(), g.legend, right(overlaid(g.zooming()))}
}

func (g *Graph) repaint() {
	g.corner.Objects = g.inCorner()
	for _, side := range g.sides {
		if side.asks != nil {
			side.asks.repaint()
		}
	}
	g.refresh()
}

func (g *Graph) zooming() fyne.CanvasObject {
	zoom := func(icon fyne.Resource, do func(graphDrawing)) *widget.Button {
		b := widget.NewButtonWithIcon("", icon, func() {
			if g.side != nil {
				do(g.side.view)
			}
		})
		b.Importance = widget.LowImportance
		return b
	}
	return container.NewHBox(
		zoom(theme.ZoomOutIcon(), func(v graphDrawing) { v.zoomBy(1 / zoomStep) }),
		zoom(theme.ZoomFitIcon(), graphDrawing.showWhole),
		zoom(theme.ZoomInIcon(), func(v graphDrawing) { v.zoomBy(zoomStep) }))
}

func (g *Graph) CanStep(back bool) bool {
	return g.side != nil && g.side.asks != nil && g.side.asks.CanStep(back)
}

func (g *Graph) Step(back bool) { g.side.asks.Step(back) }

func (g *Graph) Content() fyne.CanvasObject { return g.content }

func (g *Graph) Bar() fyne.CanvasObject { return g.bar }

var graphOpenings = map[string]graphOpening{
	"graph": {smallest: readableZoom},
	"loops": {smallest: loopsZoom, below: keyRoom, corner: true},
}

func (g *Graph) sideOf(detail string) *graphSide {
	side := g.sides[detail]
	if side == nil {
		side = &graphSide{detail: detail, shown: map[string]bool{}}
		if slices.ContainsFunc(g.views, func(v contract.RunStatusGraphView) bool { return v.Detail == detail && v.DrawnForARoom }) {
			side.asks = g.drawnForARoom(detail)
			side.view = side.asks
		} else {
			view := newGraphView(graphOpenings[detail], g.open)
			side.view, side.legend = view, func(s *contract.RunStatus) fyne.CanvasObject { return g.legendOf(s, view) }
		}
		g.sides[detail] = side
	}
	return side
}

func (g *Graph) drawnForARoom(detail string) roomDrawing {
	if detail != "main-loop" {
		return newFollowedView(g.open, g.turned, g.zooming())
	}
	v := newMainLoopView(func() { g.turn("graph") })
	v.Update(g.status)
	return v
}

func (g *Graph) Update(s *contract.RunStatus) {
	g.status = s
	for _, side := range g.sides {
		if f, follows := side.view.(interface{ Update(*contract.RunStatus) }); follows {
			f.Update(s)
		}
	}
}

func (g *Graph) turn(detail string) {
	g.Left()
	g.wanted = g.sideOf(detail)
	g.refreshBar()
	g.reveal.Visit(func() { g.hear(g.reveal.Follow(g.follow)) })
}

func (g *Graph) Load() {
	if g.stop == nil {
		g.side = g.wanted
		g.hear(g.follow)
	}
}

func (g *Graph) hear(follow Follow) {
	ctx, stop := context.WithCancel(context.Background())
	g.stop = stop
	side := g.wanted
	ask := follow(ctx, func(line []byte) { g.followed(side, cli.ParseStatus(line)) }, side.asked()...)
	if side.asks != nil {
		side.asks.fits(g.content.Size())
		side.asks.watched(ask)
	}
}

func (s *graphSide) asked() []string {
	args := []string{"status", "--watch", "--detail", s.detail}
	for _, group := range slices.Sorted(maps.Keys(s.shown)) {
		if s.shown[group] {
			args = append(args, "--show", group)
		} else {
			args = append(args, "--hide", group)
		}
	}
	if s.asks != nil {
		args = append(args, "--questions")
	}
	return args
}

func (g *Graph) toggle(group contract.RunStatusLegendGroup) {
	shown, chosen := g.side.shown[group.Word]
	if !chosen {
		shown = group.Shown
	}
	g.side.shown[group.Word] = !shown
	g.wanted = g.side
	g.Left()
	g.Load()
}

func (g *Graph) legendOf(s *contract.RunStatus, view *graphView) fyne.CanvasObject {
	rows := container.NewVBox()
	for _, k := range s.Graph.Legend {
		rows.Add(newLegendRow(k, view.pointGroup, g.toggle))
	}
	return right(overlaid(padded(4, 4, 4, 8, rows)))
}

func (g *Graph) Left() {
	g.reveal.Leave()
	if g.stop != nil {
		g.stop()
		g.stop = nil
	}
	if g.side != nil {
		g.side.view.left()
	}
}

func (g *Graph) followed(side *graphSide, s *contract.RunStatus) {
	if s != nil && s.Graph == nil {
		s = nil
	}
	side.status = s
	side.view.show(s)
	if side != g.side {
		return
	}
	g.refresh()
	if len(g.views) > 0 && !slices.ContainsFunc(g.views, func(v contract.RunStatusGraphView) bool { return v.Detail == g.wanted.detail }) {
		g.turn(g.views[0].Detail)
	}
}

func (g *Graph) refresh() {
	var s *contract.RunStatus
	g.drawing.Objects = nil
	if g.side != nil {
		s = g.side.status
		g.drawing.Objects = []fyne.CanvasObject{g.side.view}
	}
	g.legend.Objects, g.key.Objects, g.notice.Objects = nil, nil, nil
	g.corner.Hidden = g.side != nil && g.side.asks != nil
	if s != nil {
		if len(s.Graph.Views) > 0 {
			g.views = s.Graph.Views
		}
		if s.Graph.Nothing != "" {
			g.notice.Objects = []fyne.CanvasObject{widget.NewLabel(s.Graph.Nothing)}
		}
		if g.side.legend != nil {
			g.legend.Objects = []fyne.CanvasObject{g.side.legend(s)}
		}
	}
	switch {
	case g.side == nil:
		g.notice.Objects = []fyne.CanvasObject{spinner()}
	case s == nil:
		g.notice.Objects = []fyne.CanvasObject{fixedWidth(noticeWidth, banner("Not responding", "The graph shows once the app's status can be read."))}
	case s.Graph.Loops != nil:
		g.key.Objects = []fyne.CanvasObject{loopsKey(s.Graph.Loops.Key)}
	}
	g.refreshBar()
	g.content.Refresh()
}

func (g *Graph) refreshBar() {
	g.bar.Objects = nil
	if len(g.views) > 1 {
		g.bar.Objects = []fyne.CanvasObject{segments(g.views, g.wanted.detail, g.turn)}
	}
	g.bar.Refresh()
}

func segments(views []contract.RunStatusGraphView, on string, turn func(detail string)) fyne.CanvasObject {
	track := canvas.NewRectangle(tint(theme.ColorNameForeground, 13))
	track.CornerRadius = 8
	row := container.New(layout.NewCustomPaddedHBoxLayout(0))
	for _, view := range views {
		b := widget.NewButtonWithIcon(view.Title, NamedIcon(view.Icon), func() { turn(view.Detail) })
		b.Importance = widget.LowImportance
		back := canvas.NewRectangle(color.Transparent)
		back.CornerRadius = 7
		if view.Detail == on {
			back.FillColor, b.OnTapped = theme.Color(theme.ColorNameButton), func() {}
			back.StrokeColor, back.StrokeWidth = tint(theme.ColorNameForeground, 24), 1
		}
		row.Add(container.NewStack(back, b))
	}
	return container.NewStack(track, padded(2, 2, 2, 2, row))
}

func loopsKey(kinds []contract.RunStatusGraphKind) fyne.CanvasObject {
	objects := []fyne.CanvasObject{overlaid(container.NewStack())}
	for _, k := range kinds {
		title := canvas.NewText(k.Title, theme.Color(theme.ColorNameForeground))
		title.TextSize = theme.CaptionTextSize()
		objects = append(objects, container.NewHBox(container.NewCenter(sized(16, widget.NewIcon(NamedIcon(k.Icon)))), container.NewCenter(title)))
	}
	return container.New(keyLayout{}, objects...)
}

type keyLayout struct{}

const (
	keyGap    = 14
	keyRowGap = 4
	keyPad    = 10
	keyRoom   = 40
)

func (keyLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

func (keyLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	at, widest, row := fyne.NewPos(keyPad, keyPad), float32(0), float32(0)
	for _, o := range objects[1:] {
		item := o.MinSize()
		if at.X > keyPad && at.X+item.Width+keyPad > size.Width {
			at = fyne.NewPos(keyPad, at.Y+row+keyRowGap)
		}
		o.Resize(item)
		o.Move(at)
		at.X += item.Width + keyGap
		widest, row = max(widest, at.X-keyGap+keyPad), item.Height
	}
	high := at.Y + row + keyPad
	for _, o := range objects {
		o.Move(o.Position().AddXY(0, size.Height-high))
	}
	objects[0].Move(fyne.NewPos(0, size.Height-high))
	objects[0].Resize(fyne.NewSize(widest, high))
}

func overlaid(o fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(theme.Color(theme.ColorNameBackground))
	bg.CornerRadius = 10
	return container.NewStack(bg, card(false, o))
}

type legendRow struct {
	widget.BaseWidget
	group  contract.RunStatusLegendGroup
	point  func(group string)
	toggle func(contract.RunStatusLegendGroup)
}

func newLegendRow(group contract.RunStatusLegendGroup, point func(group string), toggle func(contract.RunStatusLegendGroup)) *legendRow {
	r := &legendRow{group: group, point: point, toggle: toggle}
	r.ExtendBaseWidget(r)
	return r
}

func (r *legendRow) CreateRenderer() fyne.WidgetRenderer {
	icon, colour := NamedIcon(r.group.Icon), theme.Color(theme.ColorNameForeground)
	if !r.group.Shown {
		icon, colour = theme.NewDisabledResource(icon), theme.Color(theme.ColorNameDisabled)
	}
	title := canvas.NewText(r.group.Title, colour)
	title.TextSize = theme.CaptionTextSize()
	return widget.NewSimpleRenderer(container.NewHBox(container.NewCenter(sized(16, widget.NewIcon(icon))), container.NewCenter(title)))
}

func (r *legendRow) Tapped(*fyne.PointEvent) {
	r.point("")
	r.toggle(r.group)
}

func (r *legendRow) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (r *legendRow) MouseIn(*desktop.MouseEvent) {
	if r.group.Shown {
		r.point(r.group.Word)
	}
}

func (r *legendRow) MouseMoved(*desktop.MouseEvent) {}

func (r *legendRow) MouseOut() { r.point("") }
