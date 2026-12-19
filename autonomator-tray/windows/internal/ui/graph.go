package ui

import (
	"context"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

const graphDetail = "graph"

type Graph struct {
	follow  Follow
	show    func(tray.Window)
	openURL func(string) error
	stop    context.CancelFunc

	status  *contract.RunStatus
	waiting bool
	view    *graphView
	legend  *fyne.Container
	notice  *fyne.Container
	content fyne.CanvasObject
}

func NewGraph(follow Follow, show func(tray.Window)) *Graph {
	g := &Graph{follow: follow, show: show, openURL: openURL, waiting: true, legend: container.NewVBox(), notice: container.NewStack()}
	g.view = newGraphView(g.open)
	zoom := func(icon fyne.Resource, do func()) *widget.Button {
		b := widget.NewButtonWithIcon("", icon, do)
		b.Importance = widget.LowImportance
		return b
	}
	buttons := container.NewHBox(
		zoom(theme.ZoomOutIcon(), func() { g.view.zoomBy(1 / zoomStep) }),
		zoom(theme.ZoomFitIcon(), g.view.fit),
		zoom(theme.ZoomInIcon(), func() { g.view.zoomBy(zoomStep) }))
	corner := container.NewVBox(layout.NewSpacer(), right(g.legend), right(card(false, buttons)))
	header := padded(16, 8, 16, 16, pageTitle("Graph"))
	g.content = container.NewBorder(container.NewVBox(header, widget.NewSeparator()), nil, nil, nil,
		container.NewStack(g.view, container.NewCenter(g.notice), padded(0, 12, 0, 12, corner)))
	g.refresh()
	return g
}

func (g *Graph) Content() fyne.CanvasObject { return g.content }

func (g *Graph) Load() {
	if g.stop != nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	g.stop = stop
	g.follow(ctx, graphDetail, g.followed)
}

func (g *Graph) Dropped() {
	if g.stop != nil {
		g.stop()
		g.stop = nil
	}
}

func (g *Graph) followed(s *contract.RunStatus) {
	g.waiting = false
	if s != nil {
		g.status = s
		g.view.show(s)
	}
	g.refresh()
}

func (g *Graph) refresh() {
	g.legend.Objects = nil
	if g.status != nil && g.status.Graph != nil {
		rows := container.NewVBox()
		for _, k := range g.status.Graph.Legend {
			rows.Add(container.NewHBox(container.NewCenter(sized(16, widget.NewIcon(graphIcon(k.Icon)))), caption(k.Title)))
		}
		g.legend.Objects = []fyne.CanvasObject{card(false, padded(4, 4, 4, 8, rows))}
	}
	g.notice.Objects = nil
	switch {
	case g.waiting:
		g.notice.Objects = []fyne.CanvasObject{spinner()}
	case g.status == nil || g.status.Graph == nil:
		g.notice.Objects = []fyne.CanvasObject{banner("Not responding", "The graph shows once the app's status can be read.")}
	}
	g.content.Refresh()
}

func caption(s string) fyne.CanvasObject {
	t := canvas.NewText(s, theme.Color(theme.ColorNameForeground))
	t.TextSize = theme.CaptionTextSize()
	return container.NewCenter(t)
}

func (g *Graph) open(t contract.RunStatusTarget) {
	switch a := tray.Target(t); a.Kind {
	case tray.OpenLink:
		if err := g.openURL(a.URL); err != nil {
			fyne.LogError("opening "+a.URL, err)
		}
	case tray.ShowWindow:
		g.show(a.Window)
	}
}

func opens(t contract.RunStatusTarget) bool { return t.Action != "" && t.Action != "show-app" }
