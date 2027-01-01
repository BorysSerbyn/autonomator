package ui

import (
	"encoding/json"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const aMainLoop = `{"schemaVersion": 5, "nodes": [{"key": "core", "status": {"health": "ok", "idling": true}}], "graph": {"width": 400, "height": 400, "iconSize": 1, "legend": [],
	"views": [{"icon": "graph", "title": "Relies on", "detail": "graph"}, {"icon": "circle", "title": "Main loop", "detail": "main-loop", "drawnForARoom": true}],
	"mainLoop": {"moments": 2, "says": "", "height": [400], "tints": [], "bands": [], "arrows": [],
		"views": [{"icon": "rings", "title": "Two rings"}, {"icon": "hourglass", "title": "Hourglass"}],
		"light": {"x": 200, "y": 200, "radius": 90, "opacity": [0, 1], "does": "Click for what it relies on"},
		"shapes": [{"opacity": [1], "box": {"x": [100, 200], "y": [200], "width": [60], "height": [30], "radius": [5], "tone": "paper"}}],
		"pace": {"takes": 1500, "ramp": 600, "starts": 0.2, "smooths": 80, "longest": 50, "fades": 200, "pulses": 800, "dims": 0.7}}}}`

func TestTheMainLoopTurnsIntoItsOtherViewAndItsLightOpensWhatTheAppReliesOn(t *testing.T) {
	s := showGraph(t, fyne.NewSize(700, 600))
	var loop contract.RunStatus
	if err := json.Unmarshal([]byte(aMainLoop), &loop); err != nil {
		t.Fatal(err)
	}
	s.loop = &loop
	s.views = loop.Graph.Views
	view, at := s.sideOf("main-loop").asks.(*mainLoopView), time.Now()
	view.clock = func() time.Time { return at }
	s.Graph.turn("main-loop")
	test.LaidOutObjects(s.w.Content())
	if room := s.content.Size(); s.question.Width != int(room.Width) || s.question.Height != int(room.Height)-mainLoopFoot {
		t.Fatalf("on a page of %v it asked for %+v", room, s.question)
	}
	turn := func(to string, passes time.Duration) {
		t.Helper()
		if view.title.Text != to {
			t.Fatalf("the button offers %q, not %q", view.title.Text, to)
		}
		test.Tap(view.button)
		for end := at.Add(passes); at.Before(end); at = at.Add(16 * time.Millisecond) {
			view.tick()
		}
	}
	onLight := func() fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(view.stage).AddXY(200, 200)
	}
	turn("Hourglass", 700*time.Millisecond)
	test.TapCanvas(s.w.Canvas(), onLight())
	turn("Two rings", 3*time.Second)
	test.TapCanvas(s.w.Canvas(), onLight())
	if s.side.detail != "main-loop" {
		t.Fatal("the light can be pressed while it isn't shown")
	}
	turn("Hourglass", 3*time.Second)
	test.TapCanvas(s.w.Canvas(), onLight())
	if s.wanted.detail != "graph" {
		t.Fatalf("pressing the light shows %s", s.wanted.detail)
	}
}

func TestTheLightPulsesOnlyWhileItsPageIsShown(t *testing.T) {
	s := showGraph(t, fyne.NewSize(700, 600))
	var loop contract.RunStatus
	if err := json.Unmarshal([]byte(aMainLoop), &loop); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour)
	loop.ValidUntil, loop.Nodes[0].Status.Idling = &until, false
	s.loop, s.views = &loop, loop.Graph.Views
	view := s.sideOf("main-loop").asks.(*mainLoopView)
	view.turn = mainLoopTurning{at: 1, to: 1}
	s.Graph.turn("main-loop")
	s.Update(&loop)
	if view.stage.pulse == nil {
		t.Fatal("the light doesn't pulse while an automation runs")
	}
	s.Left()
	s.Update(&loop)
	if view.stage.pulse != nil {
		t.Fatal("the light pulses on a page that isn't shown")
	}
}
