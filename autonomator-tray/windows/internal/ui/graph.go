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

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

const noticeWidth = 420

type graphSide struct {
	detail string
	shown  map[string]bool
	heard  bool
	view   *graphView
}

type Graph struct {
	follow  Follow
	stop    context.CancelFunc
	open    func(contract.RunStatusTarget)
	sides   map[string]*graphSide
	side    *graphSide
	turning *graphSide
	views   []contract.RunStatusGraphView

	bar     *fyne.Container
	drawing *fyne.Container
	legend  *fyne.Container
	key     *fyne.Container
	notice  *fyne.Container
	content fyne.CanvasObject
}

func NewGraph(follow Follow, show func(tray.Window)) *Graph {
	g := &Graph{follow: follow, bar: container.NewHBox(), drawing: container.NewStack(), legend: container.NewVBox(), key: container.NewStack(), notice: container.NewStack(),
		open: func(t contract.RunStatusTarget) { show(tray.Target(t).Window) }, sides: map[string]*graphSide{}}
	zoom := func(icon fyne.Resource, do func()) *widget.Button {
		b := widget.NewButtonWithIcon("", icon, do)
		b.Importance = widget.LowImportance
		return b
	}
	buttons := container.NewHBox(
		zoom(theme.ZoomOutIcon(), func() { g.side.view.zoomBy(1 / zoomStep) }),
		zoom(theme.ZoomFitIcon(), func() { g.side.view.showWhole() }),
		zoom(theme.ZoomInIcon(), func() { g.side.view.zoomBy(zoomStep) }))
	corner := container.NewVBox(layout.NewSpacer(), right(g.legend), right(overlaid(buttons)))
	g.content = container.NewStack(g.drawing, container.NewCenter(g.notice), padded(0, 12, 12, 12, container.NewBorder(nil, nil, nil, corner, g.key)))
	g.side = g.sideOf("graph")
	return g
}

func (g *Graph) Content() fyne.CanvasObject { return g.content }

func (g *Graph) Bar() fyne.CanvasObject { return g.bar }

var graphOpenings = map[string]graphOpening{
	"graph": {smallest: readableZoom},
	"loops": {smallest: loopsZoom, below: keyRoom, corner: true},
}

func (g *Graph) sideOf(detail string) *graphSide {
	side := g.sides[detail]
	if side == nil {
		side = &graphSide{detail: detail, shown: map[string]bool{}, view: newGraphView(graphOpenings[detail], g.open)}
		g.sides[detail] = side
	}
	return side
}

func (g *Graph) turn(detail string) {
	side := g.sideOf(detail)
	side.heard = false
	g.Left()
	t := NewTurn(Later, func(bool) {
		if g.turning == side {
			g.side = side
			g.refresh()
		}
	})
	g.turning = side
	g.hear(t.Follow(g.follow), side)
	t.Begin()
}

func (g *Graph) Load() {
	if g.stop == nil {
		g.hear(g.follow, g.side)
	}
}

func (g *Graph) hear(follow Follow, side *graphSide) {
	ctx, stop := context.WithCancel(context.Background())
	g.stop = stop
	follow(ctx, func(s *contract.RunStatus) { g.followed(side, s) }, side.asked()...)
}

func (s *graphSide) asked() []string {
	args := []string{"--detail", s.detail}
	for _, group := range slices.Sorted(maps.Keys(s.shown)) {
		if s.shown[group] {
			args = append(args, "--show", group)
		} else {
			args = append(args, "--hide", group)
		}
	}
	return args
}

func (g *Graph) toggle(group contract.RunStatusLegendGroup) {
	shown, chosen := g.side.shown[group.Word]
	if !chosen {
		shown = group.Shown
	}
	g.side.shown[group.Word] = !shown
	g.Left()
	g.Load()
}

func (g *Graph) Left() {
	g.turning = nil
	if g.stop != nil {
		g.stop()
		g.stop = nil
	}
}

func (g *Graph) followed(side *graphSide, s *contract.RunStatus) {
	if s != nil && s.Graph == nil {
		s = nil
	}
	side.heard = true
	side.view.show(s)
	if side == g.side {
		g.refresh()
	}
}

func (g *Graph) refresh() {
	var s *contract.RunStatus
	g.drawing.Objects = nil
	if g.side.heard {
		s = g.side.view.status
		g.drawing.Objects = []fyne.CanvasObject{g.side.view}
	}
	g.legend.Objects, g.key.Objects, g.notice.Objects = nil, nil, nil
	if s != nil {
		g.views = s.Graph.Views
		if s.Graph.Nothing != "" {
			g.notice.Objects = []fyne.CanvasObject{widget.NewLabel(s.Graph.Nothing)}
		}
		rows := container.NewVBox()
		for _, k := range s.Graph.Legend {
			rows.Add(newLegendRow(k, g.side.view.pointGroup, g.toggle))
		}
		g.legend.Objects = []fyne.CanvasObject{overlaid(padded(4, 4, 4, 8, rows))}
	}
	switch {
	case !g.side.heard:
		g.notice.Objects = []fyne.CanvasObject{spinner()}
	case s == nil:
		g.notice.Objects = []fyne.CanvasObject{fixedWidth(noticeWidth, banner("Not responding", "The graph shows once the app's status can be read."))}
	case s.Graph.Loops != nil:
		g.key.Objects = []fyne.CanvasObject{loopsKey(s.Graph.Loops.Key)}
	}
	if len(g.views) > 0 {
		g.bar.Objects = []fyne.CanvasObject{segments(g.views, g.side.detail, g.turn)}
	}
	g.bar.Refresh()
	g.content.Refresh()
}

func segments(views []contract.RunStatusGraphView, on string, turn func(detail string)) fyne.CanvasObject {
	track := canvas.NewRectangle(tint(theme.ColorNameForeground, 13))
	track.CornerRadius = 8
	row := container.New(layout.NewCustomPaddedHBoxLayout(0))
	for _, view := range views {
		b := widget.NewButtonWithIcon(view.Title, graphIcon(view.Icon), func() { turn(view.Detail) })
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
		objects = append(objects, container.NewHBox(container.NewCenter(sized(16, widget.NewIcon(graphIcon(k.Icon)))), container.NewCenter(title)))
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
	icon, colour := graphIcon(r.group.Icon), theme.Color(theme.ColorNameForeground)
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
