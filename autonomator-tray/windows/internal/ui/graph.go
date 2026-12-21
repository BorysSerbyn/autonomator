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
	for _, group := range slices.Sorted(maps.Keys(g.shown)) {
		if g.shown[group] {
			args = append(args, "--show", group)
		} else {
			args = append(args, "--hide", group)
		}
	}
	return args
}

func (g *Graph) toggle(group contract.RunStatusLegendGroup) {
	shown, chosen := g.shown[group.Word]
	if !chosen {
		shown = group.Shown
	}
	g.shown[group.Word] = !shown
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
			rows.Add(newLegendRow(k, g.view.pointGroup, g.toggle))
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
