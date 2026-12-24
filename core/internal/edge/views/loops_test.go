package views_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var (
	everyMinute = runstatus.Waker{Schedule: "@every 1m0s"}
	everything  = views.Hiding{Show: []string{"automation", "external", "remote"}}
)

func tends(kind runstatus.ElementKind, does string, by runstatus.Waker, writes ...string) runstatus.Element {
	return runstatus.Element{Kind: kind, Name: does, Short: does, WokenBy: by, Writes: writes}
}

func loopsDrawn(t *testing.T, h views.Hiding, below ...runstatus.Node) *runstatus.Status {
	t.Helper()
	head := runstatus.Node{Key: "core"}
	for _, n := range below {
		head.Below = append(head.Below, n.Key)
	}
	s := views.StatusAt(&runstatus.Status{Nodes: append([]runstatus.Node{head}, below...)}, runstatus.DetailLoops, h)
	if s.Graph == nil || s.Graph.Loops == nil {
		t.Fatalf("no loops are drawn: %+v", s.Graph)
	}
	return s
}

func loopOf(s *runstatus.Status, key string) *runstatus.Loop {
	for i, l := range s.Graph.Loops.Each {
		if slices.Contains(l.Things, key) {
			return &s.Graph.Loops.Each[i]
		}
	}
	return nil
}

func TestALoopClosesOnlyThroughAnActuatorAVerdictOrAController(t *testing.T) {
	s := loopsDrawn(t, views.Hiding{},
		runstatus.Node{Key: "sensed", TendedBy: []runstatus.Element{tends(runstatus.Sensor, "look", everyMinute)}},
		runstatus.Node{Key: "kept", TendedBy: []runstatus.Element{tends(runstatus.Sensor, "look", everyMinute), tends(runstatus.Actuator, "act", runstatus.Waker{Thing: "kept"})}},
		runstatus.Node{Key: "judged", JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Sensor, "look", everyMinute)}},
		runstatus.Node{Key: "pruned", TendedBy: []runstatus.Element{tends(runstatus.Controller, "prune", everyMinute)}},
		runstatus.Node{Key: "checker", TendedBy: []runstatus.Element{tends(runstatus.Sensor, "check them", everyMinute, "answered", "unanswered")}},
		runstatus.Node{Key: "answered", JudgesItself: true},
		runstatus.Node{Key: "unanswered"},
	)
	for key, want := range map[string]struct{ open, you bool }{
		"sensed": {open: true}, "kept": {}, "judged": {you: true}, "pruned": {}, "checker": {}, "answered": {you: true}, "unanswered": {open: true},
	} {
		if l := loopOf(s, key); l == nil || l.Open != want.open || (l.End != nil) != want.open || (l.You != nil) != want.you {
			t.Errorf("%s: %+v, want open %t and me closing it %t", key, l, want.open, want.you)
		}
	}
	var told []string
	for _, a := range loopOf(s, "checker").Arrows {
		told = append(told, a.To)
	}
	if fmt.Sprint(told) != "[answered unanswered]" {
		t.Errorf("the checker's arrows go to %v", told)
	}
}

func TestWhatWakesAnElementIsAnArrowWhileItsDrawnAndSaidOtherwise(t *testing.T) {
	config := runstatus.Node{Key: "stream:mine", Name: "mine", UserDefined: true, JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Controller, "prune", everyMinute)}}
	backend := runstatus.Node{Key: "backend", JudgesItself: true, TendedBy: []runstatus.Element{
		tends(runstatus.Sensor, "check", everyMinute), tends(runstatus.Sensor, "check as it changes", runstatus.Waker{Thing: "stream:mine"}),
		tends(runstatus.Controller, "decide", runstatus.Waker{Thing: "backend"}), tends(runstatus.Sensor, "hear", runstatus.Waker{Stream: "follow it"})}}
	said := func(s *runstatus.Status) map[string]string {
		wakes := map[string]string{}
		for _, m := range loopOf(s, "backend").Elements {
			wakes[strings.Join(m.Name.Lines, " ")] = "nothing"
			if m.Wake != nil {
				wakes[strings.Join(m.Name.Lines, " ")] = m.Wake.Icon.Name + " " + strings.Join(m.Wake.Lines, " ")
			}
		}
		return wakes
	}
	s := loopsDrawn(t, everything, config, backend)
	if got := fmt.Sprint(said(s)); got != "map[check:clock every 1 min check as it changes:nothing decide:nothing hear:wave follow it]" {
		t.Errorf("with both drawn, it says %s", got)
	}
	arrows := loopOf(s, "stream:mine").Arrows
	if len(arrows) != 1 || arrows[0].To != "backend" {
		t.Fatalf("the arrows are %+v", arrows)
	}
	woken := loopOf(s, "backend").Elements[0]
	if end := arrows[0].Points[len(arrows[0].Points)-1]; woken.Label != "Sensor · check as it changes" || woken.Summary != "Woken when mine changes" ||
		math.Abs(math.Hypot(end.X-woken.X, end.Y-woken.Y)-s.Graph.Loops.ElementSize/2) > 4 {
		t.Errorf("the arrow ends at %+v, and what it wakes is %+v", end, woken)
	}
	s = loopsDrawn(t, views.Hiding{}, config, backend)
	if loopOf(s, "stream:mine") != nil || s.Nodes[1].Drawn != nil || said(s)["check as it changes"] != "arrow mine changes" {
		t.Errorf("with the waker hidden, it says %v", said(s))
	}
}

func TestThingsTendedAlikeShareAFrameAndNothingInTheDrawingOverlaps(t *testing.T) {
	var nodes []runstatus.Node
	add := func(key string, mine bool, es ...runstatus.Element) {
		_, name, _ := strings.Cut(key, ":")
		nodes = append(nodes, runstatus.Node{Key: key, Name: name, UserDefined: mine, JudgesItself: true, TendedBy: es})
	}
	for i := range 40 {
		key := fmt.Sprintf("automation:routine-%d", i)
		add(key, true, tends(runstatus.Controller, "prune its history", everyMinute), tends(runstatus.Actuator, "keep its state file", runstatus.Waker{Thing: key}))
	}
	add("automation:pinged", true, tends(runstatus.Controller, "prune its history", everyMinute), tends(runstatus.Actuator, "keep its state file", runstatus.Waker{Thing: "automation:pinged"}),
		tends(runstatus.Sensor, "read its ping address", everyMinute))
	for _, name := range []string{"calendar", "gmail"} {
		add("sign-in:"+name, false, tends(runstatus.Sensor, "check it", everyMinute))
		add("plugin:"+name, false, tends(runstatus.Sensor, "check it", everyMinute), tends(runstatus.Sensor, "check it as its sign-in changes", runstatus.Waker{Thing: "sign-in:" + name}))
		add("remote:"+name, false, tends(runstatus.Sensor, "reach it", runstatus.Waker{Stream: "follow " + name}))
	}
	add("remote:the-computer-with-the-longest-name", false, tends(runstatus.Sensor, "reach it", runstatus.Waker{Stream: "follow it"}))
	add("backend", false, tends(runstatus.Sensor, "check the backend", everyMinute), tends(runstatus.Controller, "prune the week's spend", everyMinute))
	s := loopsDrawn(t, everything, nodes...)
	var together []string
	for _, l := range s.Graph.Loops.Each {
		if (l.Frame != nil) != (len(l.Things) > 1) {
			t.Errorf("%v have the frame %+v", l.Things, l.Frame)
		}
		together = append(together, fmt.Sprintf("%s %d", l.Things[0], len(l.Things)))
	}
	if got := strings.Join(together, ", "); got != "sign-in:calendar 2, plugin:calendar 2, backend 1, automation:routine-0 40, automation:pinged 1, remote:calendar 3" {
		t.Errorf("tended alike: %s", got)
	}
	if by := loopOf(s, "remote:gmail").Elements[0]; fmt.Sprint(by.Wake.Lines) != "[its own stream]" {
		t.Errorf("two remotes, each followed on a stream of its own, are woken by %v", by.Wake.Lines)
	}

	names := map[string]string{}
	for _, n := range s.Nodes[1:] {
		names[n.Name] = n.Drawn.Name.Lines[0]
	}
	if long := names["the-computer-with-the-longest-name"]; names["routine-39"] != "routine-39" || !strings.HasPrefix(long, "the-comp") || !strings.HasSuffix(long, "…est-name") {
		t.Errorf("the names are %v", names)
	}

	type circle struct {
		what         string
		x, y, radius float64
	}
	var circles []circle
	g := s.Graph
	for _, n := range s.Nodes[1:] {
		circles = append(circles, circle{n.Key, n.Drawn.X, n.Drawn.Y, g.IconSize / 2})
		if f := loopOf(s, n.Key).Frame; f != nil && (n.Drawn.X-g.IconSize/2 < f.X || n.Drawn.X+g.IconSize/2 > f.X+f.Width || n.Drawn.Y-g.IconSize/2 < f.Y || n.Drawn.Y+g.IconSize/2 > f.Y+f.Height) {
			t.Errorf("%s is outside its frame", n.Key)
		}
	}
	for _, l := range g.Loops.Each {
		for _, m := range append(l.Elements, *l.You) {
			circles = append(circles, circle{l.Things[0] + ": " + m.Label, m.X, m.Y, g.Loops.ElementSize / 2})
		}
	}
	for i, a := range circles {
		if a.x-a.radius < 0 || a.y-a.radius < 0 || a.x+a.radius > g.Width || a.y+a.radius > g.Height {
			t.Errorf("%s is outside the drawing", a.what)
		}
		for _, b := range circles[i+1:] {
			if math.Hypot(a.x-b.x, a.y-b.y) < a.radius+b.radius {
				t.Errorf("%s is on top of %s", a.what, b.what)
			}
		}
	}
}

func TestTheLoopsOpenOnInternalAndTheirLegendHasOnlyWhatIsInALoop(t *testing.T) {
	nodes := []runstatus.Node{
		{Key: "backend", JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Sensor, "check the backend", everyMinute)}},
		{Key: "automation:a", UserDefined: true, TendedBy: []runstatus.Element{tends(runstatus.Controller, "prune its history", everyMinute)}},
		{Key: "stream:cal", UserDefined: true, JudgesItself: true},
	}
	legend := func(s *runstatus.Status) string {
		var words []string
		for _, k := range s.Graph.Legend {
			words = append(words, fmt.Sprintf("%s %t", k.Word, k.Shown))
		}
		return strings.Join(words, ", ")
	}
	s := loopsDrawn(t, views.Hiding{}, nodes...)
	if got := legend(s); got != "automation false, internal true" || len(s.Graph.Loops.Each) != 1 || s.Nodes[1].Drawn.Group != "internal" {
		t.Errorf("at first the legend is %s, and drawn are %+v", got, s.Graph.Loops.Each)
	}
	s = loopsDrawn(t, views.Hiding{Hide: []string{"internal"}}, nodes...)
	if got := legend(s); got != "automation false, internal false" || len(s.Graph.Loops.Each) != 0 {
		t.Errorf("with every group hidden the legend is %s, and drawn are %+v", got, s.Graph.Loops.Each)
	}
}
