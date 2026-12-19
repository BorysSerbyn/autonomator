package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

func followedGraph(t *testing.T) (*Graph, *[]tray.Window) {
	t.Helper()
	test.NewTempApp(t)
	b, err := os.ReadFile(filepath.Join("testdata", "graph.json"))
	if err != nil {
		t.Fatal(err)
	}
	var shown []tray.Window
	follow := func(_ context.Context, detail string, on func(*contract.RunStatus)) {
		if detail == graphDetail {
			on(cli.ParseStatus(b))
		}
	}
	g := NewGraph(follow, func(w tray.Window) { shown = append(shown, w) })
	w := test.NewWindow(g.Content())
	t.Cleanup(w.Close)
	w.Resize(fyne.NewSize(900, 700))
	g.Load()
	t.Cleanup(g.Dropped)
	if g.status == nil {
		t.Fatal("the graph didn't follow the status at its detail")
	}
	return g, &shown
}

func pointAt(t *testing.T, g *Graph, key string) fyne.Position {
	t.Helper()
	n, ok := g.view.node(key)
	if !ok {
		t.Fatalf("no node %s", key)
	}
	return g.view.onScreen(n.Drawn.X, n.Drawn.Y)
}

func near(a, b fyne.Position) bool {
	d := a.Subtract(b)
	return d.X*d.X+d.Y*d.Y < 0.01
}

func litLines(g *Graph) int {
	n := 0
	for _, o := range test.WidgetRenderer(g.view).Objects() {
		if l, ok := o.(*canvas.Line); ok && l.StrokeColor == theme.Color(theme.ColorNamePrimary) {
			n++
		}
	}
	return n
}

func cardText(g *Graph) []string {
	var out []string
	for _, o := range test.WidgetRenderer(g.view).Objects() {
		if txt, ok := o.(*canvas.Text); ok && txt.Visible() {
			out = append(out, txt.Text)
		}
	}
	return out
}

func TestPointingAtANodeHighlightsItsEdgesAndSaysWhatItIs(t *testing.T) {
	g, _ := followedGraph(t)
	if lit := litLines(g); lit != 0 || len(cardText(g)) != 0 {
		t.Fatalf("before pointing: %d lines lit, %q", lit, cardText(g))
	}
	g.view.MouseMoved(&desktop.MouseEvent{PointEvent: fyne.PointEvent{Position: pointAt(t, g, "automation:meet")}})
	if lit := litLines(g); lit < 2 {
		t.Fatalf("meet's edges, up to the app and down to its stream, aren't lit: %d lines", lit)
	}
	if got := cardText(g); len(got) != 2 || got[0] != "Hook · meet" || got[1] != "Waiting for events" {
		t.Fatalf("pointing at meet: %q", got)
	}
	g.view.MouseOut()
	if lit := litLines(g); lit != 0 || len(cardText(g)) != 0 {
		t.Fatalf("after pointing away: %d lines lit, %q", lit, cardText(g))
	}
}

func TestClickingANodeOpensWhatItsAbout(t *testing.T) {
	g, shown := followedGraph(t)
	g.view.Tapped(&fyne.PointEvent{Position: pointAt(t, g, "stream:cal")})
	g.view.Tapped(&fyne.PointEvent{Position: pointAt(t, g, "core")})
	g.view.Tapped(&fyne.PointEvent{Position: pointAt(t, g, "automation:backup")})
	want := []tray.Window{{Kind: tray.StreamWindow, Name: "cal"}, {Kind: tray.AutomationWindow, Name: "backup", Review: true}}
	if len(*shown) != len(want) || (*shown)[0] != want[0] || (*shown)[1] != want[1] {
		t.Fatalf("clicking cal, the app and backup opened %+v", *shown)
	}
}

func TestTheGraphStartsReadableAndZooms(t *testing.T) {
	g, _ := followedGraph(t)
	if g.view.zoom < readableZoom || g.view.zoom > 1 {
		t.Fatalf("it starts at zoom %v", g.view.zoom)
	}
	head := pointAt(t, g, "core")
	if size := g.view.Size(); head.X < 0 || head.X > size.Width || head.Y < 0 || head.Y > size.Height {
		t.Fatalf("the app's node starts outside the view, at %v in %v", head, size)
	}
	before := g.view.zoom
	g.view.Scrolled(&fyne.ScrollEvent{PointEvent: fyne.PointEvent{Position: head}, Scrolled: fyne.NewDelta(0, wheelNotch)})
	if g.view.zoom <= before || !near(pointAt(t, g, "core"), head) {
		t.Fatalf("scrolling up over the app zoomed from %v to %v, moving it from %v to %v", before, g.view.zoom, head, pointAt(t, g, "core"))
	}
	g.view.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(30, -20)})
	if moved := pointAt(t, g, "core"); !near(moved, head.AddXY(30, -20)) {
		t.Fatalf("dragging moved the app from %v to %v", head, moved)
	}
	if g.legend.Objects == nil {
		t.Fatal("no legend")
	}
}
