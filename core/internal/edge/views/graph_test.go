package views_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestANodeOfAKeyTheEdgeDoesntKnowIsKindlessAndHidden(t *testing.T) {
	s := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{{Key: "core", Below: []string{"backend", "widget:w"}}, {Key: "backend"}, {Key: "widget:w"}}}, runstatus.DetailGraph, views.Hiding{})
	if s.Nodes[1].Drawn != nil || s.Nodes[2].Drawn != nil || len(s.Graph.Legend) != 1 || s.Graph.Legend[0].Word != "kindless" || s.Graph.Legend[0].Shown {
		t.Fatalf("kindless nodes are drawn as %+v and %+v, in the legend %+v", s.Nodes[1].Drawn, s.Nodes[2].Drawn, s.Graph.Legend)
	}
	shown := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{{Key: "core", Below: []string{"backend"}}, {Key: "backend"}}}, runstatus.DetailGraph, views.Hiding{Show: []string{"kindless"}})
	if d := shown.Nodes[1].Drawn; d == nil || d.Title != "Kindless" || d.Icon != "circle" {
		t.Fatalf("shown, a kindless node is drawn as %+v", d)
	}
}

func TestTheTreeIsDrawnInRingsAroundItsHead(t *testing.T) {
	head := runstatus.Node{Key: "core"}
	nodes := []runstatus.Node{{}}
	for i := range 80 {
		key := fmt.Sprintf("automation:a%d", i)
		head.Below = append(head.Below, key)
		n := runstatus.Node{Key: key, Name: key}
		if i%20 == 0 {
			n.Below = []string{"plugin:p"}
		}
		nodes = append(nodes, n)
	}
	nodes[0] = head
	s := views.StatusAt(&runstatus.Status{Nodes: append(nodes, runstatus.Node{Key: "plugin:p"})}, runstatus.DetailGraph, views.Hiding{})
	g, centre := s.Graph, s.Nodes[0].Drawn
	from := func(d *runstatus.Drawn) float64 { return math.Hypot(d.X-centre.X, d.Y-centre.Y) }
	if g.Width > 1.2*g.Height || g.Height > 1.2*g.Width {
		t.Fatalf("80 nodes under the head draw %vx%v, not round", g.Width, g.Height)
	}
	ring := from(s.Nodes[1].Drawn)
	for i, a := range s.Nodes {
		half := g.IconSize / 2
		if a.Drawn.X < half || a.Drawn.Y < half || a.Drawn.X > g.Width-half || a.Drawn.Y > g.Height-half {
			t.Fatalf("%s at %v,%v is outside %vx%v", a.Key, a.Drawn.X, a.Drawn.Y, g.Width, g.Height)
		}
		if strings.HasPrefix(a.Key, "automation:") && math.Abs(from(a.Drawn)-ring) > 0.001 {
			t.Fatalf("%s is off the first ring: %v from the head, not %v", a.Key, from(a.Drawn), ring)
		}
		if strings.HasPrefix(a.Key, "plugin:") && from(a.Drawn) < ring+g.IconSize {
			t.Fatalf("what the automations need isn't on a ring further out: %v from the head", from(a.Drawn))
		}
		for _, b := range s.Nodes[i+1:] {
			if math.Hypot(a.Drawn.X-b.Drawn.X, a.Drawn.Y-b.Drawn.Y) < g.IconSize+16 {
				t.Fatalf("%s crowds %s", a.Key, b.Key)
			}
		}
	}
}

func TestWhatHiddenNodesLeadToHangsFromWhatLeadsToThem(t *testing.T) {
	s := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Health: runstatus.HealthOK, Below: []string{"sensor:g", "plugin:p"}},
		{Key: "sensor:g", Below: []string{"plugin:p", "reporter:r"}, Health: runstatus.HealthError, Problems: []runstatus.Reason{{Text: "g failed", Health: runstatus.HealthError}}},
		{Key: "reporter:r", Below: []string{"permission:x", "sensor:g"}},
		{Key: "plugin:p"},
		{Key: "permission:x"},
	}}, runstatus.DetailGraph, views.Hiding{})
	var edges []string
	for _, e := range s.Nodes[0].Drawn.Edges {
		edges = append(edges, e.To)
	}
	if fmt.Sprint(edges) != "[plugin:p permission:x]" || s.Nodes[1].Drawn != nil || s.Nodes[2].Drawn != nil {
		t.Fatalf("with the components hidden, the app's edges go to %v", edges)
	}
	if head := s.Nodes[0]; head.Health != runstatus.HealthOK || len(head.Problems) != 0 {
		t.Fatalf("hiding a failing component changed the head: %+v", head)
	}
}

func TestANodeRedFromBelowSaysSoBesideItsOwnProblem(t *testing.T) {
	attention := runstatus.Reason{Text: "2 notifications to acknowledge", Health: runstatus.HealthAttention}
	s := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Health: runstatus.HealthError, Below: []string{"tool:notify_me"}},
		{Key: "tool:notify_me", Health: runstatus.HealthError, Problems: []runstatus.Reason{attention}, Unmet: []string{"permission:notifications"}, Below: []string{"permission:notifications"}},
		{Key: "permission:notifications", Health: runstatus.HealthError, Problems: []runstatus.Reason{{Text: "not granted", Health: runstatus.HealthError}}},
	}}, runstatus.DetailGraph, views.Hiding{Show: []string{"internal"}})
	want := []string{"Something below it has a problem", "Stopped by permission notifications; 2 notifications to acknowledge", "not granted"}
	for i, n := range s.Nodes {
		if n.Drawn.Summary != want[i] {
			t.Fatalf("%s, red, says %q", n.Key, n.Drawn.Summary)
		}
	}
}

func TestTheLegendIsFiveGroupsWhileEachNodeKeepsItsKindsIcon(t *testing.T) {
	below := []struct {
		key, group, icon string
		userDefined      bool
	}{
		{"automation:a", "automation", "clock", true},
		{"sensor:s", "internal", "gear", false},
		{"tool:notify_me", "internal", "wrench", false},
		{"stream:pings", "internal", "wave", false},
		{"stream:cal", "external", "wave", true},
		{"plugin:p", "external", "plug", false},
		{"sign-in:g", "external", "key", false},
		{"permission:x", "external", "lock", false},
		{"app:mail", "external", "window", true},
		{"remote:r", "remote", "server", false},
		{"backend", "kindless", "circle", false},
	}
	status := func() *runstatus.Status {
		s := &runstatus.Status{Nodes: []runstatus.Node{{Key: "core"}}}
		for _, b := range below {
			s.Nodes[0].Below = append(s.Nodes[0].Below, b.key)
			s.Nodes = append(s.Nodes, runstatus.Node{Key: b.key, UserDefined: b.userDefined})
		}
		return s
	}
	s := views.StatusAt(status(), runstatus.DetailGraph, views.Hiding{})
	var legend []string
	for _, g := range s.Graph.Legend {
		legend = append(legend, fmt.Sprintf("%s %s %s %t", g.Word, g.Title, g.Icon, g.Shown))
	}
	if got := strings.Join(legend, ", "); got != "automation Automation bolt true, internal Internal gear false, external External plug true, remote Remote server true, kindless Kindless circle false" {
		t.Fatalf("the legend is %s", got)
	}
	s = views.StatusAt(status(), runstatus.DetailGraph, views.Hiding{Show: []string{"internal", "kindless"}})
	for i, b := range below {
		if d := s.Nodes[i+1].Drawn; d == nil || d.Group != b.group || d.Icon != b.icon {
			t.Fatalf("%s is drawn as %+v, not a %s in %s", b.key, d, b.icon, b.group)
		}
	}
	if head := s.Nodes[0].Drawn; head.Icon != "home" || head.Group != "" {
		t.Fatalf("the head is drawn as %+v", head)
	}
}

func TestTheHeadIsNeverHiddenAndHasNoLegendEntry(t *testing.T) {
	s := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{
		{Key: "plugin:a", Below: []string{"plugin:b"}},
		{Key: "plugin:b"},
	}}, runstatus.DetailGraph, views.Hiding{Hide: []string{"external"}})
	if s.Nodes[0].Drawn == nil || s.Nodes[1].Drawn != nil || len(s.Graph.Legend) != 1 || s.Graph.Legend[0].Shown {
		t.Fatalf("hiding the head's group draws %+v and %+v with the legend %+v", s.Nodes[0].Drawn, s.Nodes[1].Drawn, s.Graph.Legend)
	}
}

func TestEachRemoteIsDrawnWithItsAutomationsAroundItBeyondTheFirstRing(t *testing.T) {
	entry := func(remote, name, section string) runstatus.Entry {
		target := runstatus.Target{Action: "show-run", Hook: name, Section: section, Remote: remote}
		return runstatus.Entry{Name: name, Remote: remote, Shown: runstatus.Shown{Section: section}, Health: runstatus.HealthOK, Target: target}
	}
	status := func() *runstatus.Status {
		return &runstatus.Status{
			Nodes: []runstatus.Node{
				{Key: "core", Below: []string{"automation:a", "automation:b", "remote:up", "remote:down", "remote:empty"}},
				{Key: "automation:a", Name: "a", Below: []string{"plugin:p"}},
				{Key: "automation:b", Name: "b"},
				{Key: "plugin:p", Name: "p"},
				{Key: "remote:up", Name: "up"},
				{Key: "remote:down", Name: "down"},
				{Key: "remote:empty", Name: "empty"},
			},
			Remotes: []runstatus.Remote{{Name: "up", State: runstatus.RemoteConnected}, {Name: "down", State: runstatus.RemoteUnreachable}, {Name: "empty", State: runstatus.RemoteConnected}},
			Entries: []runstatus.Entry{entry("", "a", "routines"), entry("", "b", "hooks"), entry("up", "up:z", "routines"), entry("up", "up:x", "hooks"),
				entry("up", "up:y", "routines"), entry("down", "down:w", "routines")},
		}
	}
	s := views.StatusAt(status(), runstatus.DetailGraph, views.Hiding{})
	drawn := map[string]runstatus.Node{}
	for _, n := range s.Nodes {
		drawn[n.Key] = n
	}
	edgesOf := func(key string) []string {
		var to []string
		for _, e := range drawn[key].Drawn.Edges {
			to = append(to, e.To)
		}
		return to
	}
	if got := fmt.Sprint(edgesOf("remote:up"), edgesOf("remote:down"), edgesOf("remote:empty")); got != "[automation:up:x automation:up:y automation:up:z] [] []" {
		t.Fatalf("the remotes' edges go to %s", got)
	}
	if x := drawn["automation:up:x"]; x.Drawn.Opens == nil || x.Drawn.Opens.Remote != "up" || x.Drawn.Label != "Hook · up:x" || x.Health != runstatus.HealthOK {
		t.Fatalf("up's hook is drawn as %+v", x)
	}
	if _, ok := drawn["automation:down:w"]; ok {
		t.Fatal("a remote that's down has its automations drawn")
	}
	at := func(key string) runstatus.Point { return runstatus.Point{X: drawn[key].Drawn.X, Y: drawn[key].Drawn.Y} }
	apart := func(a, b string) float64 { return math.Hypot(at(a).X-at(b).X, at(a).Y-at(b).Y) }
	ring := apart("core", "remote:up")
	for _, key := range []string{"remote:down", "remote:empty"} {
		if math.Abs(apart("core", key)-ring) > 0.001 {
			t.Fatalf("%s is %v from the app, not on the remotes' ring at %v", key, apart("core", key), ring)
		}
	}
	if first := max(apart("core", "automation:a"), apart("core", "automation:b")); ring < first+s.Graph.IconSize {
		t.Fatalf("the remotes' ring at %v isn't beyond the first, at %v", ring, first)
	}
	around := apart("remote:up", "automation:up:x")
	for _, key := range []string{"automation:up:y", "automation:up:z"} {
		if math.Abs(apart("remote:up", key)-around) > 0.001 || apart("core", key) < ring {
			t.Fatalf("%s isn't on up's circle, clear of its spoke", key)
		}
	}
	for i, a := range s.Nodes {
		for _, b := range s.Nodes[i+1:] {
			if a.Drawn != nil && b.Drawn != nil && apart(a.Key, b.Key) < s.Graph.IconSize+16 {
				t.Fatalf("%s crowds %s", a.Key, b.Key)
			}
		}
	}

	s = views.StatusAt(status(), runstatus.DetailGraph, views.Hiding{Hide: []string{"automation"}})
	for _, n := range s.Nodes[1:] {
		if (n.Drawn != nil) == strings.HasPrefix(n.Key, "automation:") {
			t.Fatalf("with automations hidden, %s is drawn: %v", n.Key, n.Drawn != nil)
		}
	}
	s = views.StatusAt(status(), runstatus.DetailGraph, views.Hiding{Hide: []string{"remote"}})
	for _, n := range s.Nodes {
		if n.Drawn != nil && n.Target.Remote != "" {
			t.Fatalf("with remotes hidden, what they run is drawn: %s", n.Key)
		}
	}
	if edges := s.Nodes[0].Drawn.Edges; len(edges) != 2 || edges[0].To != "automation:a" || edges[1].To != "automation:b" {
		t.Fatalf("with remotes hidden, the app's edges are %+v", s.Nodes[0].Drawn.Edges)
	}
}
