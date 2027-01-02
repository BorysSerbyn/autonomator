package ui

import (
	"context"
	"encoding/json"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

type shownGraph struct {
	*Graph
	t        *testing.T
	w        fyne.Window
	opened   []tray.Window
	asked    []string
	drawing  *contract.RunStatus
	loops    *contract.RunStatus
	loop     *contract.RunStatus
	question contract.RunStatusFollowedAsked
	tell     func(*contract.RunStatus)
	patience clock
}

func statuses(on func([]byte)) func(*contract.RunStatus) {
	return func(s *contract.RunStatus) {
		line, _ := json.Marshal(s)
		on(line)
	}
}

func showGraph(t *testing.T, size fyne.Size) *shownGraph {
	t.Helper()
	test.NewTempApp(t)
	test.ApplyTheme(t, Theme())
	read := func(name string) *contract.RunStatus {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return cli.ParseStatus(b)
	}
	s := &shownGraph{t: t, drawing: read("graph.json"), loops: read("loops.json")}
	follow := func(_ context.Context, on func([]byte), args ...string) func([]byte) {
		s.asked = append(s.asked, strings.Join(args, " "))
		s.tell = statuses(on)
		if args[3] != "evaluators" && args[3] != "main-loop" {
			s.tell(map[string]*contract.RunStatus{"graph": s.drawing, "loops": s.loops}[args[3]])
			return nil
		}
		return func(question []byte) {
			s.question = contract.RunStatusFollowedAsked{}
			_ = json.Unmarshal(question, &s.question)
			if args[3] == "main-loop" {
				s.loop.Graph.MainLoop.Asked = s.question
				s.tell(s.loop)
				return
			}
			s.tell(s.answer())
		}
	}
	g := NewGraph(follow, func(w tray.Window) { s.opened = append(s.opened, w) }, func() {})
	s.Graph = g
	g.reveal.after = s.patience.after
	s.w = test.NewWindow(container.NewBorder(g.Bar(), nil, nil, nil, g.Content()))
	t.Cleanup(s.w.Close)
	s.w.Resize(size)
	g.Load()
	t.Cleanup(g.Left)
	return s
}

type placed struct {
	fyne.CanvasObject
	at fyne.Position
}

func (s *shownGraph) shown() []placed {
	var out []placed
	var walk func(o fyne.CanvasObject, at fyne.Position)
	walk = func(o fyne.CanvasObject, at fyne.Position) {
		if !o.Visible() {
			return
		}
		at = at.Add(o.Position())
		out = append(out, placed{o, at})
		switch o := o.(type) {
		case *fyne.Container:
			for _, c := range o.Objects {
				walk(c, at)
			}
		case fyne.Widget:
			for _, c := range test.WidgetRenderer(o).Objects() {
				walk(c, at)
			}
		}
	}
	test.LaidOutObjects(s.w.Content())
	walk(s.w.Content(), fyne.Position{})
	return out
}

func (s *shownGraph) texts() []string {
	var out []string
	for _, o := range s.shown() {
		if txt, ok := o.CanvasObject.(*canvas.Text); ok && txt.Text != "" {
			out = append(out, txt.Text)
		}
	}
	return out
}

func (s *shownGraph) text(text string) fyne.Position {
	s.t.Helper()
	for _, o := range s.shown() {
		if txt, ok := o.CanvasObject.(*canvas.Text); ok && txt.Text == text {
			return o.at.AddXY(txt.Size().Width/2, txt.Size().Height/2)
		}
	}
	s.t.Fatalf("%q isn't shown: %q", text, s.texts())
	return fyne.Position{}
}

func (s *shownGraph) point(p fyne.Position) { test.MoveMouse(s.w.Canvas(), p) }

func (s *shownGraph) find(label string) (fyne.Position, bool) {
	area := s.w.Canvas().Size()
	for _, o := range s.shown() {
		img, ok := o.CanvasObject.(*canvas.Image)
		if !ok {
			continue
		}
		c := o.at.AddXY(img.Size().Width/2, img.Size().Height/2)
		if c.X < 0 || c.Y < 0 || c.X > area.Width || c.Y > area.Height {
			continue
		}
		s.point(c)
		if slices.Contains(s.texts(), label) {
			s.point(fyne.Position{})
			return c, true
		}
	}
	s.point(fyne.Position{})
	return fyne.Position{}, false
}

func (s *shownGraph) node(label string) fyne.Position {
	s.t.Helper()
	p, ok := s.find(label)
	if !ok {
		s.t.Fatalf("%s isn't drawn where it can be pointed at", label)
	}
	return p
}

func (s *shownGraph) scroll(p fyne.Position, dy float32) {
	for _, o := range slices.Backward(s.shown()) {
		if sc, ok := o.CanvasObject.(fyne.Scrollable); ok {
			if at := o.at; p.X >= at.X && p.Y >= at.Y && p.X <= at.X+o.Size().Width && p.Y <= at.Y+o.Size().Height {
				sc.Scrolled(&fyne.ScrollEvent{PointEvent: fyne.PointEvent{Position: p.Subtract(at), AbsolutePosition: p}, Scrolled: fyne.NewDelta(0, dy)})
				return
			}
		}
	}
}

func (s *shownGraph) pixel(p fyne.Position) color.NRGBA {
	return color.NRGBAModel.Convert(s.w.Canvas().Capture().At(int(p.X), int(p.Y))).(color.NRGBA)
}

func (s *shownGraph) button(icon fyne.Resource) *widget.Button {
	s.t.Helper()
	for _, o := range s.shown() {
		if b, ok := o.CanvasObject.(*widget.Button); ok && b.Icon == icon {
			return b
		}
	}
	s.t.Fatalf("no button with %s", icon.Name())
	return nil
}

func near(a, b fyne.Position) bool { return distance(a, b) < 1 }

func distance(a, b fyne.Position) float64 {
	d := a.Subtract(b)
	return math.Hypot(float64(d.X), float64(d.Y))
}

func middle(a, b fyne.Position) fyne.Position { return fyne.NewPos((a.X+b.X)/2, (a.Y+b.Y)/2) }

func TestPointingAtANodeLightsItsEdgesFadesTheRestAndSaysWhatItIs(t *testing.T) {
	s := showGraph(t, fyne.NewSize(900, 700))
	meet, cal, clock := s.node("Hook · meet"), s.node("Stream · cal"), s.node("Stream · the clock")
	edge := middle(meet, cal)
	before := map[fyne.Position]color.NRGBA{edge: s.pixel(edge), cal: s.pixel(cal), clock: s.pixel(clock)}
	if slices.Contains(s.texts(), "Waiting for events") {
		t.Fatalf("a card before pointing: %q", s.texts())
	}
	s.point(meet)
	if got := s.texts(); !slices.Contains(got, "Hook · meet") || !slices.Contains(got, "All good") {
		t.Fatalf("pointing at meet shows %q", got)
	}
	if s.pixel(edge) == before[edge] || s.pixel(cal) != before[cal] || s.pixel(clock) == before[clock] {
		t.Fatal("pointing at meet doesn't light its edge down to cal, or fades cal, or leaves the clock as it was")
	}
	s.point(fyne.Position{})
	if s.pixel(edge) != before[edge] || s.pixel(clock) != before[clock] || slices.Contains(s.texts(), "Waiting for events") {
		t.Fatal("pointing away leaves the graph lit")
	}
}

func TestPointingAtAGroupInTheLegendFadesTheOthers(t *testing.T) {
	s := showGraph(t, fyne.NewSize(900, 700))
	meet, clock := s.node("Hook · meet"), s.node("Stream · the clock")
	was := []color.NRGBA{s.pixel(meet), s.pixel(clock)}
	s.point(s.text("Automation"))
	if s.pixel(meet) != was[0] || s.pixel(clock) == was[1] {
		t.Fatal("pointing at Automation in the legend doesn't fade the app's own machinery and only it")
	}
}

func TestPressingAGroupInTheLegendHidesOrShowsIt(t *testing.T) {
	s := showGraph(t, fyne.NewSize(900, 700))
	hidden := *s.drawing
	graph := *hidden.Graph
	graph.Legend = slices.Clone(graph.Legend)
	for i := range graph.Legend {
		graph.Legend[i].Shown = graph.Legend[i].Word != "shared"
	}
	hidden.Graph = &graph
	s.tell(&hidden)
	for _, o := range s.shown() {
		if txt, ok := o.CanvasObject.(*canvas.Text); ok && txt.Text == "Shared" && txt.Color != theme.Color(theme.ColorNameDisabled) {
			t.Fatal("a hidden group isn't greyed in the legend")
		}
	}
	for _, group := range []string{"Shared", "Internal", "Internal"} {
		test.TapCanvas(s.w.Canvas(), s.text(group))
	}
	want := []string{"status --watch --detail graph", "status --watch --detail graph --show shared", "status --watch --detail graph --hide internal --show shared", "status --watch --detail graph --show internal --show shared"}
	if !slices.Equal(s.asked, want) {
		t.Fatalf("pressing Shared, Internal and Internal again asks for %q", s.asked)
	}
}

func TestClickingANodeOpensWhatItsAbout(t *testing.T) {
	s := showGraph(t, fyne.NewSize(900, 700))
	for _, label := range []string{"Stream · cal", "Autonomator", "Routine · backup", "Stream · the clock", "Routine · lab:sync"} {
		test.TapCanvas(s.w.Canvas(), s.node(label))
	}
	want := []tray.Window{{Kind: tray.StreamWindow, Name: "cal"}, {Kind: tray.AutomationWindow, Name: "backup", Review: true},
		{Kind: tray.AutomationWindow, Name: "lab:sync", Review: true}}
	if !slices.Equal(s.opened, want) {
		t.Fatalf("clicking cal, the app, backup, the clock and lab's sync opened %+v", s.opened)
	}
}

func TestTheGraphStartsReadableZoomsMovesAndFitsTheWhole(t *testing.T) {
	s := showGraph(t, fyne.NewSize(400, 285))
	head, side := s.node("Autonomator"), s.node("Routine · backup")
	if _, shown := s.find("Internal · permissions"); shown {
		t.Fatal("a tree too big to show whole at half size starts smaller")
	}
	if slices.Contains(s.texts(), "meet") {
		t.Fatal("names are shown below full size")
	}
	s.scroll(head, wheelNotch)
	if further := s.node("Routine · backup"); !near(s.node("Autonomator"), head) || distance(head, further) <= distance(head, side) {
		t.Fatal("scrolling up over the app doesn't zoom in around it")
	}
	s.scroll(head, wheelNotch*3)
	if !slices.Contains(s.texts(), "meet") {
		t.Fatalf("names aren't shown from full size: %q", s.texts())
	}
	test.Drag(s.w.Canvas(), head, 30, -20)
	if moved := s.node("Autonomator"); !near(moved, head.AddXY(30, -20)) {
		t.Fatalf("dragging moved the app from %v to %v", head, moved)
	}
	test.Tap(s.button(theme.ZoomFitIcon()))
	if _, shown := s.find("Internal · permissions"); !shown {
		t.Fatal("fitting doesn't show the whole drawing")
	}
}

func TestTheGraphSaysWhenTheStatusCantBeRead(t *testing.T) {
	s := showGraph(t, fyne.NewSize(900, 700))
	cal := s.node("Stream · cal")
	s.tell(nil)
	if got := s.texts(); !slices.Contains(got, "Not responding") || slices.Contains(got, "Stream") {
		t.Fatalf("with no status it shows %q", got)
	}
	s.point(cal)
	test.TapCanvas(s.w.Canvas(), cal)
	if len(s.opened) > 0 || slices.Contains(s.texts(), "Stream · cal") {
		t.Fatal("the last graph is still there to point at and click")
	}
}

func (s *shownGraph) turn(title string) {
	s.t.Helper()
	for _, o := range s.shown() {
		if b, ok := o.CanvasObject.(*widget.Button); ok && b.Text == title {
			test.Tap(b)
			return
		}
	}
	s.t.Fatalf("no button %q", title)
}

func TestTheGraphStaysUntilItsOtherSideIsRead(t *testing.T) {
	s := showGraph(t, fyne.NewSize(900, 700))
	s.follow = func(_ context.Context, on func([]byte), _ ...string) func([]byte) {
		s.tell = statuses(on)
		return nil
	}
	s.turn("Control loops")
	if spinning(s.Content()) || s.side.detail != "graph" {
		t.Fatal("the graph is gone before its other side is read")
	}
	s.patience.pass()
	s.tell(s.loops)
	if !spinning(s.Content()) {
		t.Fatal("it said that it's read for a moment only")
	}
	s.patience.pass()
	if spinning(s.Content()) || s.side.detail != "loops" {
		t.Fatal("the other side never came")
	}
}

func TestTheLoopsAndTheGraphEachKeepTheirOwnGroups(t *testing.T) {
	s := showGraph(t, fyne.NewSize(1400, 1000))
	test.TapCanvas(s.w.Canvas(), s.text("Shared"))
	s.turn("Control loops")
	test.TapCanvas(s.w.Canvas(), s.text("Internal"))
	s.turn("Relies on")
	s.turn("Control loops")
	want := []string{"status --watch --detail graph", "status --watch --detail graph --hide shared", "status --watch --detail loops", "status --watch --detail loops --hide internal", "status --watch --detail graph --hide shared", "status --watch --detail loops --hide internal"}
	if !slices.Equal(s.asked, want) {
		t.Fatalf("it asked for %q", s.asked)
	}
}

func TestTheLoopsSayWhatTendsAThingAndWhatClosesItsLoop(t *testing.T) {
	s := showGraph(t, fyne.NewSize(2100, 1400))
	s.turn("Control loops")
	for _, want := range []string{"the clock", "read the wakes", "no actuator,", "outside", "Sensor", "You, told by the status"} {
		if !slices.Contains(s.texts(), want) {
			t.Errorf("no %q in %q", want, s.texts())
		}
	}
	s.point(s.node("Sensor · read the wakes"))
	if !slices.Contains(s.texts(), "Woken by watch for wakes") {
		t.Errorf("pointing at a sensor shows %q", s.texts())
	}
	s.point(fyne.Position{})
	s.node("Controller · prune its history")
	s.scroll(s.text("the clock"), -wheelNotch*4)
	if slices.Contains(s.texts(), "read the wakes") {
		t.Error("the words are shown too small to read")
	}
	test.TapCanvas(s.w.Canvas(), s.node("Routine · backup"))
	if len(s.opened) != 1 || s.opened[0].Name != "backup" {
		t.Errorf("clicking backup opened %+v", s.opened)
	}
}

func TestTheLoopsWithNoGroupShownStillHaveTheirLegend(t *testing.T) {
	s := showGraph(t, fyne.NewSize(900, 700))
	none := *s.loops
	graph := *none.Graph
	graph.Width, graph.Height, graph.Nothing = 0, 0, "Every group is hidden."
	graph.Loops = &contract.RunStatusLoops{Key: graph.Loops.Key}
	none.Graph, none.Nodes = &graph, none.Nodes[:1]
	s.loops = &none
	s.turn("Control loops")
	test.Tap(s.button(theme.ZoomFitIcon()))
	if got := s.texts(); !slices.Contains(got, "Internal") || !slices.Contains(got, "Actuator") || !slices.Contains(got, "Relies on") {
		t.Fatalf("with every group hidden it shows %q", got)
	}
}
