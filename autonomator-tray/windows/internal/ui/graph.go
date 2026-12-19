package ui

import (
	"context"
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

type Graph struct {
	follow Follow
	show   func(tray.Window)
	stop   context.CancelFunc
	heard  bool
	shown  map[string]bool

	view    *graphView
	legend  *fyne.Container
	notice  *fyne.Container
	content fyne.CanvasObject
}

func NewGraph(follow Follow, show func(tray.Window)) *Graph {
	g := &Graph{follow: follow, show: show, shown: map[string]bool{}, legend: container.NewVBox(), notice: container.NewStack()}
	g.view = newGraphView(func(t contract.RunStatusTarget) { g.show(tray.Target(t).Window) })
	zoom := func(icon fyne.Resource, do func()) *widget.Button {
		b := widget.NewButtonWithIcon("", icon, do)
		b.Importance = widget.LowImportance
		return b
	}
	buttons := container.NewHBox(
		zoom(theme.ZoomOutIcon(), func() { g.view.zoomBy(1 / zoomStep) }),
		zoom(theme.ZoomFitIcon(), g.view.showWhole),
		zoom(theme.ZoomInIcon(), func() { g.view.zoomBy(zoomStep) }))
	corner := container.NewVBox(layout.NewSpacer(), right(g.legend), right(overlaid(buttons)))
	header := padded(16, 8, 16, 16, pageTitle("Graph"))
	g.content = container.NewBorder(container.NewVBox(header, widget.NewSeparator()), nil, nil, nil,
		container.NewStack(g.view, container.NewCenter(g.notice), padded(0, 12, 0, 12, corner)))
	g.refresh(nil)
	return g
}

func (g *Graph) Content() fyne.CanvasObject { return g.content }

func (g *Graph) Load() {
	if g.stop != nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	g.stop = stop
	g.follow(ctx, g.followed, g.asked()...)
}

func (g *Graph) asked() []string {
	args := []string{"--detail", "graph"}
	for _, kind := range slices.Sorted(maps.Keys(g.shown)) {
		if g.shown[kind] {
			args = append(args, "--show", kind)
		} else {
			args = append(args, "--hide", kind)
		}
	}
	return args
}

func (g *Graph) toggle(kind contract.RunStatusLegendKind) {
	shown, chosen := g.shown[kind.Hide]
	if !chosen {
		shown = kind.Shown
	}
	g.shown[kind.Hide] = !shown
	g.Left()
	g.Load()
}

func (g *Graph) Left() {
	if g.stop != nil {
		g.stop()
		g.stop = nil
	}
}

func (g *Graph) followed(s *contract.RunStatus) {
	g.heard = true
	if s != nil && s.Graph == nil {
		s = nil
	}
	g.view.show(s)
	g.refresh(s)
}

func (g *Graph) refresh(s *contract.RunStatus) {
	g.legend.Objects = nil
	if s != nil {
		rows := container.NewVBox()
		for _, k := range s.Graph.Legend {
			rows.Add(newLegendRow(k, g.view.pointKind, g.toggle))
		}
		g.legend.Objects = []fyne.CanvasObject{overlaid(padded(4, 4, 4, 8, rows))}
	}
	g.notice.Objects = nil
	switch {
	case !g.heard:
		g.notice.Objects = []fyne.CanvasObject{spinner()}
	case s == nil:
		g.notice.Objects = []fyne.CanvasObject{fixedWidth(noticeWidth, banner("Not responding", "The graph shows once the app's status can be read."))}
	}
	g.content.Refresh()
}

func overlaid(o fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(theme.Color(theme.ColorNameBackground))
	bg.CornerRadius = 10
	return container.NewStack(bg, card(false, o))
}

type legendRow struct {
	widget.BaseWidget
	kind   contract.RunStatusLegendKind
	point  func(*contract.RunStatusGraphKind)
	toggle func(contract.RunStatusLegendKind)
}

func newLegendRow(kind contract.RunStatusLegendKind, point func(*contract.RunStatusGraphKind), toggle func(contract.RunStatusLegendKind)) *legendRow {
	r := &legendRow{kind: kind, point: point, toggle: toggle}
	r.ExtendBaseWidget(r)
	return r
}

func (r *legendRow) CreateRenderer() fyne.WidgetRenderer {
	icon, colour := graphIcon(r.kind.Icon), theme.Color(theme.ColorNameForeground)
	if !r.kind.Shown {
		icon, colour = theme.NewDisabledResource(icon), theme.Color(theme.ColorNameDisabled)
	}
	title := canvas.NewText(r.kind.Title, colour)
	title.TextSize = theme.CaptionTextSize()
	return widget.NewSimpleRenderer(container.NewHBox(container.NewCenter(sized(16, widget.NewIcon(icon))), container.NewCenter(title)))
}

func (r *legendRow) Tapped(*fyne.PointEvent) {
	if r.kind.Hide != "" {
		r.point(nil)
		r.toggle(r.kind)
	}
}

func (r *legendRow) Cursor() desktop.Cursor {
	if r.kind.Hide != "" {
		return desktop.PointerCursor
	}
	return desktop.DefaultCursor
}

func (r *legendRow) MouseIn(*desktop.MouseEvent) {
	if r.kind.Shown {
		r.point(&r.kind.RunStatusGraphKind)
	}
}

func (r *legendRow) MouseMoved(*desktop.MouseEvent) {}

func (r *legendRow) MouseOut() { r.point(nil) }
