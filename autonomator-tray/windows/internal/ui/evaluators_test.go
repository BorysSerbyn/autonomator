package ui

import (
	"encoding/json"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func showEvaluators(t *testing.T, size fyne.Size) (*shownGraph, func(time.Duration)) {
	t.Helper()
	s := showGraph(t, size)
	view, at := s.sideOf("evaluators").view.(*evaluatorsView), time.Now()
	view.clock = func() time.Time { return at }
	s.turn("Relies on")
	s.Graph.turn("evaluators")
	return s, func(passed time.Duration) {
		at = at.Add(passed)
		view.tick()
	}
}

func (s *shownGraph) lastAsked() string {
	return strings.TrimPrefix(s.asked[len(s.asked)-1], "status --watch --detail evaluators")
}

func TestPressingALineOfTheEvaluatorsAsksForItOpenedOrAsOneLine(t *testing.T) {
	s, _ := showEvaluators(t, fyne.NewSize(1100, 900))
	test.TapCanvas(s.w.Canvas(), s.text("backup"))
	if got := s.lastAsked(); got != " --open automation:backup" {
		t.Fatalf("pressing backup asked for %q", got)
	}
	test.TapCanvas(s.w.Canvas(), s.text("Automation"))
	if got := s.lastAsked(); got != " --hide automation --open automation:backup" {
		t.Fatalf("pressing its group asked for %q", got)
	}
	patience := &clock{}
	s.reveal.after = patience.after
	s.turn("Relies on")
	s.Graph.turn("evaluators")
	if got := s.lastAsked(); got != " --hide automation --open automation:backup" {
		t.Fatalf("coming back asked for %q", got)
	}
	s.w.Resize(fyne.NewSize(400, 900))
	test.LaidOutObjects(s.w.Content())
	patience.pass()
	if got := s.lastAsked(); !strings.HasSuffix(got, " --tall") {
		t.Fatalf("in a narrow window it asked for %q", got)
	}
}

func TestWhatAChangeTurnsRedStaysAsItWasUntilItsLightArrives(t *testing.T) {
	s, pass := showEvaluators(t, fyne.NewSize(1100, 900))
	pass(10 * time.Second)
	var red contract.RunStatus
	line, _ := json.Marshal(s.each)
	_ = json.Unmarshal(line, &red)
	red.Nodes[0].Status.Health = "error"
	brought := red.Graph.Evaluators.Changes[0]
	brought.Key = "a later one"
	red.Graph.Evaluators.Changes = []contract.RunStatusChange{brought}
	view := s.side.view.(*evaluatorsView)
	home, _ := view.now.mark("core")
	circle := func() color.NRGBA {
		at := view.onScreen(home.X-home.Width/2, home.Y)
		return s.pixel(fyne.CurrentApp().Driver().AbsolutePositionForObject(view).Add(at).AddXY(1, 0))
	}
	before := circle()
	s.tell(&red)
	arrives := time.Duration(brought.Play.Statuses[len(brought.Play.Statuses)-1].At) * time.Millisecond
	pass(arrives - 50*time.Millisecond)
	if circle() != before {
		t.Fatal("the app's circle turned before the light got to it")
	}
	pass(100 * time.Millisecond)
	if circle() == before {
		t.Fatal("the light got to the app's circle, and it didn't turn")
	}
	pass(10 * time.Second)
	if view.animation != nil {
		t.Fatal("it's still being drawn with nothing left to play")
	}
}

func TestWithoutDevModeOnlyTheFirstViewIsLeft(t *testing.T) {
	s, _ := showEvaluators(t, fyne.NewSize(1100, 900))
	views := s.each.Graph.Views
	unread := *s.each
	unread.Graph.Views, unread.Graph.Evaluators = nil, nil
	s.tell(&unread)
	if s.side.detail != "evaluators" || !slices.Contains(s.texts(), "Evaluators") {
		t.Fatal("a status that couldn't be had took the view away")
	}
	s.each.Graph.Views, s.drawing.Graph.Views = views[:1], views[:1]
	s.tell(s.each)
	if s.side.detail != "graph" || slices.Contains(s.texts(), "Relies on") {
		t.Fatalf("it shows %s, with %q", s.side.detail, s.texts())
	}
}
