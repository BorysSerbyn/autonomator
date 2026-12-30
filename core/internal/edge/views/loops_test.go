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
	everything  = views.HowDrawn{Show: []string{"automation", "remote"}}
)

func tends(kind runstatus.ElementKind, does string, by runstatus.Waker) runstatus.Element {
	return runstatus.Element{Kind: kind, Name: does, Short: does, WokenBy: by}
}

func loopsDrawn(t *testing.T, h views.HowDrawn, below ...runstatus.Node) *runstatus.Status {
	t.Helper()
	head := runstatus.Node{Key: "core"}
	for _, n := range below {
		head.Below = append(head.Below, n.Key)
	}
	s := statusAt(&runstatus.Status{Nodes: append([]runstatus.Node{head}, below...)}, runstatus.DetailLoops, h)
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

func arrowsFrom(s *runstatus.Status, key string) (arrows []runstatus.Line) {
	for _, line := range loopOf(s, key).Lines {
		if line.To != "" {
			arrows = append(arrows, line)
		}
	}
	return arrows
}

func TestALoopClosesOnlyThroughAnActuatorAVerdictOrAController(t *testing.T) {
	s := loopsDrawn(t, views.HowDrawn{},
		runstatus.Node{Key: "sensed", TendedBy: []runstatus.Element{tends(runstatus.Sensor, "look", everyMinute)}},
		runstatus.Node{Key: "kept", TendedBy: []runstatus.Element{tends(runstatus.Sensor, "look", everyMinute), tends(runstatus.Actuator, "act", runstatus.Waker{Thing: "kept"})}},
		runstatus.Node{Key: "judged", JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Sensor, "look", everyMinute)}},
		runstatus.Node{Key: "pruned", TendedBy: []runstatus.Element{tends(runstatus.Controller, "prune", everyMinute)}},
		runstatus.Node{Key: "checker", TendedBy: []runstatus.Element{tends(runstatus.Sensor, "check them", everyMinute)}},
		runstatus.Node{Key: "answered", JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Controller, "take its answer", runstatus.Waker{Thing: "checker"})}},
	)
	for key, want := range map[string]struct{ open, you bool }{
		"sensed": {open: true}, "kept": {}, "judged": {you: true}, "pruned": {}, "checker": {}, "answered": {you: true},
	} {
		if l := loopOf(s, key); l == nil || l.Open != want.open || (l.End != nil) != want.open || (l.You != nil) != want.you {
			t.Errorf("%s: %+v, want open %t and me closing it %t", key, l, want.open, want.you)
		}
	}
	if to := arrowsFrom(s, "checker"); len(to) != 1 || to[0].To != "answered" {
		t.Errorf("the checker's arrows go to %+v", to)
	}
}

func TestTheAppsBoxIsTriggeredByTheAnswersOfTheThingsItAsks(t *testing.T) {
	nodes := []runstatus.Node{
		{Key: "core", Below: []string{"config", "provider:claude-code"}, TendedBy: []runstatus.Element{tends(runstatus.Controller, "make what should exist", runstatus.Waker{Answers: []string{"config", "stream:mine"}})}},
		{Key: "config", JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Controller, "take in the config file", everyMinute)}},
		{Key: "provider:claude-code", JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Sensor, "check", everyMinute)}},
		{Key: "stream:mine", UserDefined: true, JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Controller, "prune", everyMinute)}},
	}
	drawn := func(h views.HowDrawn) *runstatus.Status {
		return statusAt(&runstatus.Status{Nodes: slices.Clone(nodes)}, runstatus.DetailLoops, h)
	}
	s := drawn(everything)
	if l := loopOf(s, "core"); l == nil || l.Group != "internal" || l.Open {
		t.Fatalf("the app's box: %+v", l)
	}
	for key, asked := range map[string]bool{"config": true, "stream:mine": true, "provider:claude-code": false} {
		if to := arrowsFrom(s, key); (len(to) == 1 && to[0].To == "core") != asked {
			t.Errorf("the arrows of %s go to %+v", key, to)
		}
	}
	if s := drawn(views.HowDrawn{Hide: []string{"internal"}, Show: []string{"automation"}}); loopOf(s, "core") != nil || loopOf(s, "stream:mine") == nil {
		t.Errorf("with internal hidden, drawn are %+v", s.Graph.Loops.Each)
	}
}

func TestWhatTriggersAnElementIsAnArrowWhileItsDrawnAndSaidOtherwise(t *testing.T) {
	config := runstatus.Node{Key: "stream:mine", Name: "mine", UserDefined: true, JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Controller, "prune", everyMinute)}}
	backend := runstatus.Node{Key: "provider:claude-code", JudgesItself: true, TendedBy: []runstatus.Element{
		tends(runstatus.Sensor, "count", everyMinute), tends(runstatus.Sensor, "check", runstatus.Waker{Schedule: "@every 1m0s", Thing: "stream:mine"}),
		tends(runstatus.Controller, "decide", runstatus.Waker{Thing: "provider:claude-code"}), tends(runstatus.Sensor, "hear", runstatus.Waker{Stream: "follow it", Schedule: "@every 1m0s"})}}
	said := func(s *runstatus.Status) map[string]string {
		triggers := map[string]string{}
		for _, m := range loopOf(s, "provider:claude-code").Elements {
			triggers[strings.Join(m.Name.Lines, " ")] = "nothing"
			if m.Wake != nil {
				triggers[strings.Join(m.Name.Lines, " ")] = m.Wake.Icon.Name + " " + strings.Join(m.Wake.Lines, " ")
			}
		}
		return triggers
	}
	s := loopsDrawn(t, everything, config, backend)
	if got := fmt.Sprint(said(s)); got != "map[check:clock every 1 min count:clock every 1 min decide:nothing hear:clock every 1 min, or follow it]" {
		t.Errorf("with both drawn, it says %s", got)
	}
	arrows := arrowsFrom(s, "stream:mine")
	if len(arrows) != 1 || arrows[0].To != "provider:claude-code" {
		t.Fatalf("the arrows are %+v", arrows)
	}
	checked := loopOf(s, "provider:claude-code").Elements[0]
	if end := arrows[0].Points[len(arrows[0].Points)-1]; checked.Label != "Sensor · check" || checked.Summary != "Triggered every 1 min, and when the stream mine changes" ||
		math.Abs(math.Hypot(end.X-checked.X, end.Y-checked.Y)-s.Graph.Loops.ElementSize/2) > 4 {
		t.Errorf("the arrow ends at %+v, and what it triggers is %+v", end, checked)
	}
	s = loopsDrawn(t, views.HowDrawn{}, config, backend)
	if loopOf(s, "stream:mine") != nil || s.Nodes[1].Drawn != nil || said(s)["check"] != "clock every 1 min, or the stream mine changes" {
		t.Errorf("with what triggers it hidden, it says %v", said(s))
	}
}

func TestThingsTendedAlikeShareAFrameAndEachThingDrawnHasAKeyOfItsOwn(t *testing.T) {
	var nodes []runstatus.Node
	add := func(key string, mine bool, es ...runstatus.Element) {
		_, name, _ := strings.Cut(key, ":")
		for i := range es {
			es[i].Name += " of " + key
		}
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
		add("plugin:"+name, false, tends(runstatus.Sensor, "check it", runstatus.Waker{Schedule: "@every 1m0s", Thing: "sign-in:" + name}))
		add("remote:"+name, false, tends(runstatus.Sensor, "reach it", runstatus.Waker{Stream: "follow " + name}))
	}
	add("remote:the-computer-with-the-longest-name", false, tends(runstatus.Sensor, "reach it", runstatus.Waker{Stream: "follow it"}))
	add("provider:claude-code", false, tends(runstatus.Sensor, "check the backend", everyMinute), tends(runstatus.Controller, "prune the week's spend", everyMinute))
	s := loopsDrawn(t, everything, nodes...)
	var together []string
	for _, l := range s.Graph.Loops.Each {
		if (l.Frame != nil) != (len(l.Things) > 1) {
			t.Errorf("%v have the frame %+v", l.Things, l.Frame)
		}
		together = append(together, fmt.Sprintf("%s %d", l.Things[0], len(l.Things)))
	}
	if got := strings.Join(together, ", "); got != "sign-in:calendar 2, plugin:calendar 2, provider:claude-code 1, automation:routine-0 40, automation:pinged 1, remote:calendar 3" {
		t.Errorf("tended alike: %s", got)
	}
	if by := loopOf(s, "remote:gmail").Elements[0]; fmt.Sprint(by.Wake.Lines) != "[its own stream]" {
		t.Errorf("two remotes, each followed on a stream of its own, are triggered by %v", by.Wake.Lines)
	}

	names := map[string]string{}
	for _, n := range s.Nodes[1:] {
		names[n.Name] = n.Drawn.Name.Lines[0]
	}
	if long := names["the-computer-with-the-longest-name"]; names["routine-39"] != "routine-39" || !strings.HasPrefix(long, "the-comp") || !strings.HasSuffix(long, "…est-name") {
		t.Errorf("the names are %v", names)
	}

	pointedAt := map[string]string{}
	seen := func(d runstatus.Drawn) {
		if was, twice := pointedAt[d.Key]; twice || d.Key == "" {
			t.Errorf("%q and %q are both keyed %q", was, d.Label, d.Key)
		}
		pointedAt[d.Key] = d.Label
	}
	for _, n := range s.Nodes[1:] {
		seen(*n.Drawn)
	}
	for _, l := range s.Graph.Loops.Each {
		for _, d := range append(l.Elements, *l.You) {
			seen(d)
		}
	}
}

func TestTheLoopsOpenOnTheAppsOwnAndTheirLegendHasOnlyWhatIsInALoop(t *testing.T) {
	nodes := []runstatus.Node{
		{Key: "provider:claude-code", JudgesItself: true, TendedBy: []runstatus.Element{tends(runstatus.Sensor, "check the backend", everyMinute)}},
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
	s := loopsDrawn(t, views.HowDrawn{}, nodes...)
	if got := legend(s); got != "automation false, shared true" || len(s.Graph.Loops.Each) != 1 || s.Graph.Nothing != "" || s.Nodes[1].Drawn.Group != "shared" {
		t.Errorf("at first the legend is %s, and drawn are %+v", got, s.Graph.Loops.Each)
	}
	s = loopsDrawn(t, views.HowDrawn{Hide: []string{"shared"}}, nodes...)
	if got := legend(s); got != "automation false, shared false" || len(s.Graph.Loops.Each) != 0 || s.Graph.Nothing != "Every group is hidden." {
		t.Errorf("with every group hidden the legend is %s, drawn are %+v, and it says %q", got, s.Graph.Loops.Each, s.Graph.Nothing)
	}
	if s = loopsDrawn(t, views.HowDrawn{}); s.Graph.Nothing != "Nothing here is in a control loop." {
		t.Errorf("with nothing in a loop it says %q", s.Graph.Nothing)
	}
}
