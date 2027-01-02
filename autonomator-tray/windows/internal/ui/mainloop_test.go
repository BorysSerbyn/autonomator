package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const aMainLoop = `{"schemaVersion": 5, "nodes": [], "graph": {"width": 400, "height": 400, "iconSize": 1, "legend": [],
	"views": [{"icon": "graph", "title": "Relies on", "detail": "graph"}, {"icon": "circle", "title": "Main loop", "detail": "main-loop", "drawnForARoom": true}],
	"mainLoop": {"foot": 50, "says": "", "height": [400], "tints": [], "bands": [], "arrows": [],
		"views": [{"icon": "rings", "title": "Two rings"}, {"icon": "hourglass", "title": "Hourglass"}],
		"light": {"x": 200, "y": 200, "radius": 90, "opacity": [0, 1], "does": "Click for what it relies on"},
		"shapes": [{"opacity": [1], "box": {"x": [100, 200], "y": [200], "width": [60], "height": [30], "radius": [5], "tone": "paper"}}],
		"pace": {"takes": 1500, "ramp": 600, "starts": 0.2, "smooths": 80, "longest": 50, "fades": 200, "pulses": 800, "dims": 0.7}, "tones": {"paper": {"light": "#ffffff", "dark": "#000000"}}, "veil": 0.5, "outline": 1, "tip": {"corners": [], "outline": 1}}}}`

func showMainLoop(t *testing.T) (s *shownGraph, turn func(to string, passes time.Duration)) {
	t.Helper()
	s = showGraph(t, fyne.NewSize(700, 600))
	if s.loop = cli.ParseStatus([]byte(aMainLoop)); s.loop == nil {
		t.Fatal("it can't be read")
	}
	s.views = s.loop.Graph.Views
	view, at := s.mainLoop, time.Now()
	view.clock = func() time.Time { return at }
	s.Graph.turn("main-loop")
	test.LaidOutObjects(s.w.Content())
	return s, func(to string, passes time.Duration) {
		t.Helper()
		if view.title.Text != to {
			t.Fatalf("the button offers %q, not %q", view.title.Text, to)
		}
		test.Tap(view.button)
		for end := at.Add(passes); at.Before(end); at = at.Add(16 * time.Millisecond) {
			view.tick()
		}
	}
}

func TestTheMainLoopTurnsIntoItsOtherViewAndItsLightOpensWhatTheAppReliesOn(t *testing.T) {
	s, turn := showMainLoop(t)
	if room := s.content.Size(); s.question.Width != int(room.Width) || s.question.Height != int(room.Height) {
		t.Fatalf("on a page of %v it asked for %+v", room, s.question)
	}
	onLight := func() fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(s.mainLoop.stage).AddXY(200, 200)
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

func TestAMainLoopLeftHalfwayIsWholeOnceItsShownAgain(t *testing.T) {
	s, turn := showMainLoop(t)
	turn("Hourglass", 700*time.Millisecond)
	s.Left()
	s.Load()
	if drawn := s.mainLoop.stage.picture.at; drawn != 1 || s.mainLoop.title.Text != "Two rings" {
		t.Fatalf("it's drawn %.2f of the way to the hourglass, and the button offers %q", drawn, s.mainLoop.title.Text)
	}
}

func TestTheLightPulsesOnlyWhileItsPageIsShown(t *testing.T) {
	s, turn := showMainLoop(t)
	turn("Hourglass", 3*time.Second)
	until := time.Now().Add(time.Hour)
	runs := &contract.RunStatus{ValidUntil: &until, Nodes: []contract.RunStatusNode{{Status: contract.RunStatusNodeStatus{Health: "ok"}}}}
	s.Update(runs)
	if s.mainLoop.stage.pulse == nil {
		t.Fatal("the light doesn't pulse while an automation runs")
	}
	s.Left()
	s.Update(runs)
	if s.mainLoop.stage.pulse != nil {
		t.Fatal("the light pulses on a page that isn't shown")
	}
}

func TestWhatTheLightSaysIsDrawnAsSoonAsItsPointedAt(t *testing.T) {
	s, turn := showMainLoop(t)
	turn("Hourglass", 3*time.Second)
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(s.mainLoop.stage).AddXY(200, 200)
	drawn := drawnSoFar(s.w)
	test.MoveMouse(s.w.Canvas(), at)
	if s.mainLoop.stage.card.back.Hidden || !drawn.again {
		t.Fatalf("pointed at, its card is hidden: %v, and the page is drawn again: %v", s.mainLoop.stage.card.back.Hidden, drawn.again)
	}
}

type drawnApp struct {
	fyne.App
	driver *drawnDriver
}

func (a drawnApp) Driver() fyne.Driver { return a.driver }

type drawnDriver struct {
	fyne.Driver
	canvas *drawnCanvas
	knows  map[fyne.CanvasObject]bool
}

func (d *drawnDriver) CanvasForObject(o fyne.CanvasObject) fyne.Canvas {
	if !d.knows[o] {
		return nil
	}
	return d.canvas
}

type drawnCanvas struct {
	fyne.Canvas
	again bool
}

func (c *drawnCanvas) Refresh(fyne.CanvasObject) { c.again = true }

func (c *drawnCanvas) SetDirty() { c.again = true }

func drawnSoFar(w fyne.Window) *drawnCanvas {
	app, c := fyne.CurrentApp(), &drawnCanvas{Canvas: w.Canvas()}
	d := &drawnDriver{app.Driver(), c, map[fyne.CanvasObject]bool{}}
	for _, o := range test.LaidOutObjects(w.Content()) {
		d.knows[o] = o.Visible()
	}
	fyne.SetCurrentApp(drawnApp{app, d})
	return c
}
