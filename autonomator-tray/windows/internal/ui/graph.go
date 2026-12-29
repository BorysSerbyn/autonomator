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

type graphSide struct {
	detail string
	shown  map[string]bool
	opened string
	narrow bool
	status *contract.RunStatus
	view   graphDrawing
	beside func(*contract.RunStatus) fyne.CanvasObject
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

	bar     *fyne.Container
	drawing *fyne.Container
	legend  *fyne.Container
	strip   *fyne.Container
	key     *fyne.Container
	notice  *fyne.Container
	content fyne.CanvasObject
}

func NewGraph(follow Follow, show func(tray.Window)) *Graph {
	g := &Graph{follow: follow, bar: container.NewHBox(), drawing: container.NewStack(), legend: container.NewVBox(), strip: container.NewVBox(), key: container.NewStack(), notice: container.NewStack(),
		open: func(t contract.RunStatusTarget) { show(tray.Target(t).Window) }, sides: map[string]*graphSide{}}
	g.reveal = NewReveal(Later, func(whole bool) {
		g.side = nil
		if whole {
			g.side = g.wanted
		}
		g.refresh()
	})
	zoom := func(icon fyne.Resource, do func(graphDrawing)) *widget.Button {
		b := widget.NewButtonWithIcon("", icon, func() {
			if g.side != nil {
				do(g.side.view)
			}
		})
		b.Importance = widget.LowImportance
		return b
	}
	buttons := container.NewHBox(
		zoom(theme.ZoomOutIcon(), func(v graphDrawing) { v.zoomBy(1 / zoomStep) }),
		zoom(theme.ZoomFitIcon(), graphDrawing.showWhole),
		zoom(theme.ZoomInIcon(), func(v graphDrawing) { v.zoomBy(zoomStep) }))
	corner := container.NewVBox(layout.NewSpacer(), g.legend, right(overlaid(buttons)))
	g.content = container.NewStack(g.drawing, container.NewCenter(g.notice), padded(0, 12, 12, 12, container.NewBorder(nil, g.strip, nil, corner, g.key)))
	g.wanted = g.sideOf("graph")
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
		side = &graphSide{detail: detail, shown: map[string]bool{}}
		if detail == "evaluators" {
			g.drawEvaluators(side)
		} else {
			view := newGraphView(graphOpenings[detail], g.open)
			side.view, side.beside = view, func(s *contract.RunStatus) fyne.CanvasObject { return g.legendOf(s, view) }
		}
		g.sides[detail] = side
	}
	return side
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
	follow(ctx, func(line []byte) { g.followed(side, cli.ParseStatus(line)) }, side.asked()...)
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
	if s.opened != "" {
		args = append(args, "--open", s.opened)
	}
	if s.narrow {
		args = append(args, "--tall")
	}
	return args
}

func (g *Graph) toggle(group contract.RunStatusLegendGroup) {
	shown, chosen := g.side.shown[group.Word]
	if !chosen {
		shown = group.Shown
	}
	g.side.shown[group.Word] = !shown
	g.askAgain(g.side)
}

func (g *Graph) askAgain(side *graphSide) {
	if side == g.side {
		g.wanted = side
		g.Left()
		g.Load()
	}
}

func (g *Graph) drawEvaluators(side *graphSide) {
	var view *evaluatorsView
	press := func(p contract.RunStatusPress) {
		if p.Flag == "open" {
			side.opened = p.Word
		} else {
			side.shown[p.Word] = p.Flag == "show"
		}
		g.askAgain(side)
	}
	narrowed := func(narrow bool) {
		side.narrow = narrow
		g.askAgain(side)
	}
	view = newEvaluatorsView(g.open, press, narrowed, func() {
		if side == g.side {
			g.refreshBeside()
		}
	}, func(do func()) { g.reveal.after(0, do) })
	side.view, side.beside = view, func(*contract.RunStatus) fyne.CanvasObject { return latestChanges(view) }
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
	g.legend.Objects, g.strip.Objects, g.key.Objects, g.notice.Objects = nil, nil, nil, nil
	if s != nil {
		if len(s.Graph.Views) > 0 {
			g.views = s.Graph.Views
		}
		if s.Graph.Nothing != "" {
			g.notice.Objects = []fyne.CanvasObject{widget.NewLabel(s.Graph.Nothing)}
		}
		g.refreshBeside()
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

func (g *Graph) refreshBeside() {
	place, other := g.legend, g.strip
	if g.side.narrow {
		place, other = other, place
	}
	place.Objects, other.Objects = nil, nil
	if s := g.side.status; s != nil {
		place.Objects = []fyne.CanvasObject{g.side.beside(s)}
	}
	g.legend.Refresh()
	g.strip.Refresh()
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
