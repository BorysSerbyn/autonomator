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

func TestTheCardTellsOfTheLastChangePlayedToItsEnd(t *testing.T) {
	s, pass := showEvaluators(t, fyne.NewSize(1100, 900))
	view, changes, ran := s.side.view.(*evaluatorsView), s.each.Graph.Evaluators.Changes, s.each.Graph.Evaluators.Ran
	ranOnlyIn := func(key string) bool { _, later := view.now.changes[changes[2].Key].fills[key]; return !later }
	i := slices.IndexFunc(changes[0].Play.Fills, func(f contract.RunStatusFill) bool { return f.New && ranOnlyIn(f.Evaluator) })
	view.hover(changes[0].Play.Fills[i].Evaluator, "")
	if says := s.texts(); slices.Contains(says, ran.New) || slices.Contains(says, ran.Not) {
		t.Fatalf("no change was played to its end yet, and the card says %q", says)
	}
	pass(10 * time.Second)
	if says := s.texts(); !slices.Contains(says, ran.New) {
		t.Fatalf("the change it ran in was played, and the card says %q", says)
	}
	view.replayed(changes[2].Key)
	if says := s.texts(); !slices.Contains(says, ran.New) {
		t.Fatalf("another is only being played, and the card says %q", says)
	}
	pass(10 * time.Second)
	if says := s.texts(); !slices.Contains(says, ran.Not) {
		t.Fatalf("one it didn't run in was played, and the card says %q", says)
	}
}

func TestAnyOfTheLatestChangesCanBeScrolledToAndPlayedAgain(t *testing.T) {
	s, _ := showEvaluators(t, fyne.NewSize(1100, 900))
	view, changes := s.side.view.(*evaluatorsView), s.each.Graph.Evaluators.Changes
	list := view.latest.scroll
	test.Scroll(s.w.Canvas(), fyne.CurrentApp().Driver().AbsolutePositionForObject(list).AddXY(5, 5), 0, -10000)
	rows := list.Content.(*fyne.Container).Objects
	if len(rows) != len(changes) || list.Offset.Y != list.Content.MinSize().Height-list.Size().Height {
		t.Fatalf("it lists %d of %d changes, scrolled to %v", len(rows), len(changes), list.Offset)
	}
	test.Tap(rows[len(rows)-1].(*latestRow))
	oldest := changes[len(changes)-1].Key
	on := list.Content.(*fyne.Container).Objects[len(rows)-1].(*latestRow)
	if view.playing.Key != oldest || !on.shown || on.Position().Y+on.MinSize().Height > list.Offset.Y+list.Size().Height {
		t.Fatalf("pressing the oldest plays %s, and it's at %v of a list scrolled to %v", view.playing.Key, on.Position(), list.Offset)
	}
	s.w.Resize(fyne.NewSize(1100, 600))
	first, second := changes[0], changes[0]
	first.Key, second.Key = "first", "second"
	for _, c := range []contract.RunStatusChange{first, second} {
		s.each.Graph.Evaluators.Changes = slices.Insert(slices.Clone(s.each.Graph.Evaluators.Changes), 0, c)
		s.tell(s.each)
	}
	on = list.Content.(*fyne.Container).Objects[1].(*latestRow)
	if !on.shown || on.Position().Y+on.MinSize().Height > list.Offset.Y+list.Size().Height {
		t.Fatalf("another came while one played, which is at %v of a list scrolled to %v", on.Position(), list.Offset)
	}
	list.ScrollToBottom()
	scrolled := list.Offset
	s.tell(s.each)
	if scrolled.Y == 0 || list.Offset != scrolled {
		t.Fatalf("a status with nothing new moved the list from %v to %v", scrolled, list.Offset)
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
