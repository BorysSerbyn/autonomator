package views_test

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/icons"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestANodeOfAKeyTheEdgeDoesntKnowIsInternalAndHidden(t *testing.T) {
	status := &runstatus.Status{Nodes: []runstatus.Node{{Key: "core", Below: []string{"config", "widget:w"}}, {Key: "config"}, {Key: "widget:w"}}}
	s := statusAt(status, runstatus.DetailGraph, views.HowDrawn{})
	if s.Nodes[1].Drawn != nil || s.Nodes[2].Drawn != nil || len(s.Graph.Legend) != 1 || s.Graph.Legend[0].Word != "internal" || s.Graph.Legend[0].Shown {
		t.Fatalf("they're drawn as %+v and %+v, in the legend %+v", s.Nodes[1].Drawn, s.Nodes[2].Drawn, s.Graph.Legend)
	}
	shown := statusAt(status, runstatus.DetailGraph, views.HowDrawn{Show: []string{"internal"}})
	if d := shown.Nodes[1].Drawn; d == nil || d.Title != "Internal" || d.Icon != "circle" {
		t.Fatalf("shown, the config is drawn as %+v", d)
	}
}

func TestTheTreeIsDrawnInRingsAroundItsHead(t *testing.T) {
	head := runstatus.Node{Key: "core"}
	nodes := []runstatus.Node{{}}
	for i := range 80 {
		key := fmt.Sprintf("automation:a%d", i)
		head.Below = append(head.Below, key)
		n := runstatus.Node{Key: key, Name: key, UserDefined: true}
		if i%20 == 0 {
			n.Below = []string{"plugin:p"}
		}
		nodes = append(nodes, n)
	}
	nodes[0] = head
	s := statusAt(&runstatus.Status{Nodes: append(nodes, runstatus.Node{Key: "plugin:p"})}, runstatus.DetailGraph, views.HowDrawn{})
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
		if strings.HasPrefix(a.Key, "automation:") && math.Abs(from(a.Drawn)-ring) > 0.3 {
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

func TestAFollowedGraphIsDrawnAsAFreshOneIs(t *testing.T) {
	node := func(key string, health runstatus.Health, below ...string) runstatus.Node {
		return runstatus.Node{Key: key, Status: runstatus.NodeStatus{Health: health}, UserDefined: true, Below: below}
	}
	a, plugin := node("automation:a", runstatus.HealthOK, "plugin:p"), node("plugin:p", runstatus.HealthOK)
	followed := statusesAt(runstatus.DetailGraph, views.HowDrawn{})
	for i, nodes := range [][]runstatus.Node{
		{node("core", runstatus.HealthOK, "automation:a"), a, plugin},
		{node("core", runstatus.HealthError, "automation:a"), node("automation:a", runstatus.HealthError, "plugin:p"), plugin},
		{node("core", runstatus.HealthOK, "automation:a", "automation:b"), a, plugin, node("automation:b", runstatus.HealthOK)},
		{node("core", runstatus.HealthOK, "automation:a", "automation:b"), a, plugin, node("automation:b", runstatus.HealthOK, "plugin:p")},
		{node("core", runstatus.HealthOK, "automation:a"), node("automation:a", runstatus.HealthOK)},
	} {
		s := &runstatus.Status{Nodes: nodes}
		if is, fresh := followed(s), statusAt(s, runstatus.DetailGraph, views.HowDrawn{}); !reflect.DeepEqual(is, fresh) {
			t.Fatalf("update %d is drawn as %+v, afresh as %+v", i, is, fresh)
		}
	}
}

func TestWhatHiddenNodesLeadToHangsFromWhatLeadsToThem(t *testing.T) {
	s := statusAt(&runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthOK}, Below: []string{"tool:g", "stream:p"}},
		{Key: "tool:g", Below: []string{"stream:p", "tool:r"}, Status: runstatus.NodeStatus{Health: runstatus.HealthError}, Problems: []runstatus.Reason{{Text: "g failed", Health: runstatus.HealthError}}},
		{Key: "tool:r", Below: []string{"app:x", "tool:g"}},
		{Key: "stream:p", UserDefined: true},
		{Key: "app:x", UserDefined: true},
	}}, runstatus.DetailGraph, views.HowDrawn{})
	var edges []string
	for _, e := range s.Nodes[0].Drawn.Edges {
		edges = append(edges, e.To)
	}
	if fmt.Sprint(edges) != "[stream:p app:x]" || s.Nodes[1].Drawn != nil || s.Nodes[2].Drawn != nil {
		t.Fatalf("with the app's own machinery hidden, its edges go to %v", edges)
	}
	if head := s.Nodes[0]; head.Status.Health != runstatus.HealthOK || len(head.Problems) != 0 {
		t.Fatalf("hiding a failing tool changed the head: %+v", head)
	}
}

func TestEachNodeKeepsItsKindsTitleAndIconWhateverItsGroup(t *testing.T) {
	below := []struct {
		key, group, title, icon string
		userDefined             bool
	}{
		{"automation:a", "automation", "Automation", "clock", true},
		{"tool:notify_me", "internal", "Tool", "wrench", false},
		{"stream:app-events", "internal", "Stream", "wave", false},
		{"stream:cal", "automation", "Stream", "wave", true},
		{"plugin:p", "automation", "Plugin", "plug", false},
		{"sign-in:g", "automation", "Sign-in", "key", false},
		{"dataset:d", "automation", "Dataset", "database", true},
		{"permission:x", "automation", "Permission", "lock", false},
		{"app:mail", "automation", "App", "window", true},
		{"remote:r", "remote", "Remote", "server", false},
		{"config", "internal", "Internal", "circle", false},
		{"provider:claude-code", "shared", "Provider", "server", false},
	}
	status := func() *runstatus.Status {
		s := &runstatus.Status{Nodes: []runstatus.Node{{Key: "core"}}}
		for _, b := range below {
			s.Nodes = append(s.Nodes, runstatus.Node{Key: b.key, UserDefined: b.userDefined})
			above := &s.Nodes[0]
			if b.group == "automation" && b.key != "automation:a" {
				above = &s.Nodes[1]
			}
			above.Below = append(above.Below, b.key)
		}
		return s
	}
	s := statusAt(status(), runstatus.DetailGraph, views.HowDrawn{})
	var legend []string
	for _, g := range s.Graph.Legend {
		legend = append(legend, fmt.Sprintf("%s %s %s %t", g.Word, g.Title, g.Icon, g.Shown))
	}
	if got := strings.Join(legend, ", "); got != "automation Automation bolt true, internal Internal gear false, shared Shared graph false, remote Remote server true" {
		t.Fatalf("the legend is %s", got)
	}
	s = statusAt(status(), runstatus.DetailGraph, views.HowDrawn{Show: []string{"internal", "shared"}})
	for i, b := range below {
		if d := s.Nodes[i+1].Drawn; d == nil || d.Group != b.group || d.Title != b.title || d.Icon != b.icon {
			t.Fatalf("%s is drawn as %+v, not a %s, a %s in %s", b.key, d, b.title, b.icon, b.group)
		}
		if !slices.Contains(icons.Names, b.icon) {
			t.Fatalf("the contract has no %s, so no window can read a graph with %s", b.icon, b.key)
		}
	}
	if head := s.Nodes[0].Drawn; head.Icon != "home" || head.Group != "" {
		t.Fatalf("the head is drawn as %+v", head)
	}
}

func TestWhatIInstalledAndWhatOnlyItReliesOnIsAutomation(t *testing.T) {
	installed := func(key string, below ...string) runstatus.Node {
		return runstatus.Node{Key: key, UserDefined: true, Below: below}
	}
	s := statusAt(&runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Below: []string{"automation:a", "tool:notify_me"}},
		installed("automation:a", "plugin:p", "stream:cal", "tool:notify_me"),
		{Key: "plugin:p", Below: []string{"sign-in:p", "permission:files"}},
		{Key: "sign-in:p"},
		{Key: "permission:files"},
		installed("stream:cal", "app:mail"),
		installed("app:mail"),
		{Key: "tool:notify_me", Below: []string{"permission:notifications"}},
		{Key: "permission:notifications"},
	}}, runstatus.DetailGraph, views.HowDrawn{Show: []string{"internal"}})
	groups := map[string][]string{}
	for _, n := range s.Nodes[1:] {
		groups[n.Drawn.Group] = append(groups[n.Drawn.Group], n.Key)
	}
	if got := fmt.Sprint(groups); got != "map[automation:[automation:a plugin:p sign-in:p permission:files stream:cal app:mail] internal:[tool:notify_me permission:notifications]]" {
		t.Fatalf("the groups are %s", got)
	}
}

func TestWhatEveryPromptReliesOnIsAGroupOfItsOwnHiddenAtFirst(t *testing.T) {
	status := func() *runstatus.Status {
		return &runstatus.Status{Nodes: []runstatus.Node{
			{Key: "core", Below: []string{"automation:a", "automation:b", "provider:claude-code"}},
			{Key: "automation:a", UserDefined: true, Below: []string{"provider:claude-code"}},
			{Key: "automation:b", UserDefined: true, Below: []string{"provider:claude-code"}},
			{Key: "provider:claude-code"},
		}}
	}
	for show, lines := range map[string]int{"internal": 2, "shared": 5} {
		s := statusAt(status(), runstatus.DetailGraph, views.HowDrawn{Show: []string{show}})
		drawn := 0
		for _, n := range s.Nodes {
			if n.Drawn != nil {
				drawn += len(n.Drawn.Edges)
			}
		}
		if is := s.Nodes[3].Drawn != nil; drawn != lines || is != (show == "shared") {
			t.Errorf("showing %s: %d lines, the backend drawn %v", show, drawn, is)
		}
	}
}

func TestTheHeadIsNeverHiddenAndHasNoLegendEntry(t *testing.T) {
	s := statusAt(&runstatus.Status{Nodes: []runstatus.Node{
		{Key: "stream:a", UserDefined: true, Below: []string{"app:b"}},
		{Key: "app:b", UserDefined: true},
	}}, runstatus.DetailGraph, views.HowDrawn{Hide: []string{"automation"}})
	if s.Nodes[0].Drawn == nil || s.Nodes[1].Drawn != nil || len(s.Graph.Legend) != 1 || s.Graph.Legend[0].Shown {
		t.Fatalf("hiding the head's group draws %+v and %+v with the legend %+v", s.Nodes[0].Drawn, s.Nodes[1].Drawn, s.Graph.Legend)
	}
}

func TestEachRemoteIsDrawnWithItsAutomationsAroundItBeyondTheFirstRing(t *testing.T) {
	automation := func(remote, name, section string) runstatus.Node {
		return runstatus.Node{Key: "automation:" + name, Name: name, Target: runstatus.Target{Action: "show-run", Hook: name, Section: section, Remote: remote}}
	}
	theirs := func(key string) runstatus.Node {
		return runstatus.Node{Key: key, Target: runstatus.Target{Action: "show-remotes", Remote: "up"}}
	}
	withBelow := func(n runstatus.Node, below ...string) runstatus.Node {
		n.Below = below
		return n
	}
	status := func() *runstatus.Status {
		return &runstatus.Status{Nodes: []runstatus.Node{
			{Key: "core", Below: []string{"automation:a", "automation:b", "remote:up", "remote:down", "remote:empty"}},
			withBelow(automation("", "a", "routines"), "stream:p"),
			automation("", "b", "hooks"),
			{Key: "stream:p", Name: "p", UserDefined: true},
			{Key: "remote:up", Name: "up", Below: []string{"up:provider:claude-code", "automation:up:x", "automation:up:y", "automation:up:z", "tool:up:s"}},
			theirs("up:provider:claude-code"),
			theirs("tool:up:s"),
			theirs("sign-in:up:g"),
			withBelow(automation("up", "up:x", "hooks"), "sign-in:up:g"),
			automation("up", "up:y", "routines"),
			automation("up", "up:z", "routines"),
			{Key: "remote:down", Name: "down"},
			{Key: "remote:empty", Name: "empty"},
		}}
	}
	s := statusAt(status(), runstatus.DetailGraph, views.HowDrawn{Show: []string{"internal"}})
	var legend []string
	for _, g := range s.Graph.Legend {
		legend = append(legend, g.Word)
	}
	if fmt.Sprint(legend) != "[automation remote]" {
		t.Fatalf("what a remote relies on is in the legend: %v", legend)
	}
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
	if got := fmt.Sprint(edgesOf("remote:up"), edgesOf("remote:down"), edgesOf("remote:empty")); got != "[automation:up:x automation:up:y automation:up:z] [] []" || len(edgesOf("automation:up:x")) != 0 {
		t.Fatalf("the remotes' edges go to %s", got)
	}
	if x := drawn["automation:up:x"]; x.Drawn.Opens == nil || x.Drawn.Opens.Remote != "up" || x.Drawn.Label != "Hook · up:x" {
		t.Fatalf("up's hook is drawn as %+v", x)
	}
	at := func(key string) runstatus.Point { return runstatus.Point{X: drawn[key].Drawn.X, Y: drawn[key].Drawn.Y} }
	apart := func(a, b string) float64 { return math.Hypot(at(a).X-at(b).X, at(a).Y-at(b).Y) }
	ring := apart("core", "remote:up")
	for _, key := range []string{"remote:down", "remote:empty"} {
		if math.Abs(apart("core", key)-ring) > 0.3 {
			t.Fatalf("%s is %v from the app, not on the remotes' ring at %v", key, apart("core", key), ring)
		}
	}
	if first := max(apart("core", "automation:a"), apart("core", "automation:b")); ring < first+s.Graph.IconSize {
		t.Fatalf("the remotes' ring at %v isn't beyond the first, at %v", ring, first)
	}
	around := apart("remote:up", "automation:up:x")
	for _, key := range []string{"automation:up:y", "automation:up:z"} {
		if math.Abs(apart("remote:up", key)-around) > 0.3 || apart("core", key) < ring {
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

	s = statusAt(status(), runstatus.DetailGraph, views.HowDrawn{Hide: []string{"automation"}})
	for _, n := range s.Nodes[1:] {
		if n.Target.Action != "show-remotes" && n.Drawn != nil && !strings.HasPrefix(n.Key, "remote:") {
			t.Fatalf("with automations hidden, %s is drawn: %v", n.Key, n.Drawn != nil)
		}
	}
	s = statusAt(status(), runstatus.DetailGraph, views.HowDrawn{Hide: []string{"remote"}})
	var to []string
	for _, e := range s.Nodes[0].Drawn.Edges {
		to = append(to, e.To)
	}
	if fmt.Sprint(to) != "[automation:a automation:b]" {
		t.Fatalf("with remotes hidden, the app's edges go to %v", to)
	}
	for _, n := range s.Nodes {
		if n.Target.Remote != "" && n.Drawn != nil {
			t.Fatalf("with remotes hidden, %s is drawn", n.Key)
		}
	}
}
