package ui

import (
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
)

func (s *shownGraph) answer() *contract.RunStatus {
	name := s.question.Graph
	if name == "" {
		name = "everything"
	}
	b, err := os.ReadFile(filepath.Join("testdata", "followed-"+name+".json"))
	if err != nil {
		s.t.Fatal(err)
	}
	is := cli.ParseStatus(b)
	is.Graph.Followed.Asked = s.question
	return is
}

func showFollowed(t *testing.T) (*shownGraph, *followedView, func(time.Duration)) {
	t.Helper()
	s := showGraph(t, fyne.NewSize(750, 720))
	view, at := s.sideOf("evaluators").asks.(*followedView), time.Now()
	view.clock = func() time.Time { return at }
	s.Graph.turn("evaluators")
	test.LaidOutObjects(s.w.Content())
	return s, view, func(passed time.Duration) {
		at = at.Add(passed)
		view.tick()
		view.tick()
	}
}

func (s *shownGraph) onStage(v *followedView, x, y float64) fyne.Position {
	return fyne.CurrentApp().Driver().AbsolutePositionForObject(v.stage).Add(v.stage.onScreen(x, y))
}

func TestAPressInWhatsFollowedAsksForThatAndBackForWhatItWas(t *testing.T) {
	s, view, pass := showFollowed(t)
	room := s.content.Size()
	if s.question.Graph != "" || s.question.Width != int(room.Width) || s.question.Height != int(room.Height) {
		t.Fatalf("on a page of %v it first asked for %+v", room, s.question)
	}
	test.TapCanvas(s.w.Canvas(), s.text("Status"))
	pass(10 * time.Second)
	if s.question.Graph != "status" {
		t.Fatalf("pressing Status asked for %+v", s.question)
	}
	test.TapCanvas(s.w.Canvas(), s.text("backup"))
	if !slices.Contains(s.question.Open, "status automation:backup") {
		t.Fatalf("pressing backup asked for %+v", s.question)
	}
	health := view.now.marks["automation:backup: status"]
	test.TapCanvas(s.w.Canvas(), s.onStage(view, health.X, health.Y))
	if len(s.opened) != 1 || s.opened[0].Kind != tray.AutomationWindow || s.opened[0].Name != "backup" {
		t.Fatalf("pressing backup's status opened %+v", s.opened)
	}
	s.w.Resize(fyne.NewSize(900, 720))
	test.LaidOutObjects(s.w.Content())
	if s.question.Graph != "status" || s.question.Width != int(s.content.Size().Width) {
		t.Fatalf("in a wider window it asked for %+v", s.question)
	}
	s.Step(true)
	if s.question.Graph != "" || s.CanStep(true) || !s.CanStep(false) {
		t.Fatalf("back asked for %+v", s.question)
	}
}

func TestWhatAChangeTurnsRedStaysAsItWasUntilItsLightArrives(t *testing.T) {
	s, view, pass := showFollowed(t)
	view.goes(contract.RunStatusFollowedAsked{Graph: "status"})
	pass(10 * time.Second)
	red := s.answer()
	is := red.Graph.Followed
	circle := &is.Marks[slices.IndexFunc(is.Marks, func(m contract.RunStatusFollowedMark) bool { return m.Kind == "app" })]
	circle.Health = "error"
	is.Shown.Key = "a later one"
	is.Changes.Each = slices.Insert(is.Changes.Each, 0, is.Changes.Each[0])
	is.Changes.Each[0].Key = is.Shown.Key
	shows := func() color.NRGBA { return s.pixel(s.onStage(view, circle.X-circle.Width/2, circle.Y).AddXY(1, 0)) }
	before := shows()
	s.tell(red)
	arrives := time.Duration(is.Shown.Play.Reach[slices.IndexFunc(is.Shown.Play.Reach, func(r contract.RunStatusFollowedArrival) bool { return r.Key == circle.Key })].At) * time.Millisecond
	pass(arrives - 50*time.Millisecond)
	if shows() != before {
		t.Fatal("the app's circle turned before the light got to it")
	}
	pass(100 * time.Millisecond)
	if shows() == before {
		t.Fatal("the light got to the app's circle, and it didn't turn")
	}
	pass(10 * time.Second)
	if view.animation != nil {
		t.Fatal("it's still being drawn with nothing left to play")
	}
}

func TestWhatAChangeBringsComesWithItsLight(t *testing.T) {
	s, view, pass := showFollowed(t)
	pass(10 * time.Second)
	brings := s.answer()
	is := brings.Graph.Followed
	is.Marks = append(is.Marks, contract.RunStatusFollowedMark{Key: "new", Kind: "box", Colour: "accent", X: 300, Y: 300, Width: 20, Height: 20})
	is.Shown.Key, is.Changes.Each[0].Key = "a later one", "a later one"
	is.Shown.Play.Reach = append(is.Shown.Play.Reach, contract.RunStatusFollowedArrival{Key: "new", At: 400})
	shows := func() color.NRGBA { return s.pixel(s.onStage(view, 300, 300)) }
	before := shows()
	s.tell(brings)
	pass(350 * time.Millisecond)
	if shows() != before {
		t.Fatal("it's there before the light that brings it")
	}
	for range 20 {
		pass(20 * time.Millisecond)
	}
	if shows() == before {
		t.Fatal("its light arrived, and it isn't there")
	}
}

func TestAnyOfTheLatestChangesCanBePlayedAgain(t *testing.T) {
	s, view, pass := showFollowed(t)
	pass(10 * time.Second)
	oldest := view.now.Changes.Each[2]
	test.TapCanvas(s.w.Canvas(), s.text(view.now.Changes.Latest+" ⌃"))
	test.TapCanvas(s.w.Canvas(), s.text(oldest.What))
	if s.question.Change != oldest.Key || !view.replays && view.playing == nil {
		t.Fatalf("pressing the oldest asked for %+v", s.question)
	}
	if slices.Contains(s.texts(), view.now.Changes.Title) {
		t.Fatal("the list is still over the drawing")
	}
}

func TestAPressLandsThoughAChangeComesWhileTheButtonIsDown(t *testing.T) {
	s, _, _ := showFollowed(t)
	under := func() any {
		o := test.LaidOutObjects(s.w.Content())
		return o[slices.IndexFunc(o, func(o fyne.CanvasObject) bool { r, is := o.(*followedLegendRow); return is && r.graph.Word == "status" })]
	}
	pressed := under()
	s.tell(s.answer())
	if under() != pressed {
		t.Error("the button comes up over another Status than it went down on")
	}
}

type lightDesktop struct{ fyne.Theme }

func (d lightDesktop) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return d.Theme.Color(name, theme.VariantLight)
}

func TestAnOpenPageTakesTheDesktopsNewColours(t *testing.T) {
	s, _, pass := showFollowed(t)
	pass(10 * time.Second)
	test.ApplyTheme(t, lightDesktop{Theme()})
	turned := s.w.Canvas().Capture()
	s.Graph.turn("graph")
	s.Graph.turn("evaluators")
	pass(10 * time.Second)
	if !reflect.DeepEqual(turned, s.w.Canvas().Capture()) {
		t.Error("it doesn't look as one opened in those colours does")
	}
}

func TestWithoutDevModeOnlyTheFirstViewIsLeft(t *testing.T) {
	s, _, _ := showFollowed(t)
	unread := s.answer()
	unread.Graph.Views, unread.Graph.Followed = nil, nil
	s.tell(unread)
	if s.side.detail != "evaluators" || !slices.Contains(s.texts(), "Evaluators") {
		t.Fatal("a status that couldn't be had took the view away")
	}
	without := s.answer()
	without.Graph.Views, s.drawing.Graph.Views = without.Graph.Views[:1], without.Graph.Views[:1]
	s.tell(without)
	if s.side.detail != "graph" || slices.Contains(s.texts(), "Relies on") {
		t.Fatalf("it shows %s, with %q", s.side.detail, s.texts())
	}
}
