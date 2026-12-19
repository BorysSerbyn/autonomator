package views_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestEveryKindIsDrawnWithATitleAndAnIcon(t *testing.T) {
	for _, kind := range runstatus.Kinds {
		s := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{{Key: string(kind), Kind: kind}}}, runstatus.DetailGraph, views.Hiding{})
		if d := s.Nodes[0].Drawn; d == nil || d.Title == "" || d.Icon == "" {
			t.Errorf("%s is drawn as %+v", kind, d)
		}
	}
}

func TestTheTreeIsDrawnInRingsAroundItsHead(t *testing.T) {
	head := runstatus.Node{Key: "core", Kind: runstatus.KindCore}
	nodes := []runstatus.Node{{}}
	for i := range 80 {
		key := fmt.Sprintf("remote:r%d", i)
		head.Below = append(head.Below, key)
		n := runstatus.Node{Key: key, Kind: runstatus.KindRemote, Name: key}
		if i%20 == 0 {
			n.Below = []string{"sign-in:s"}
		}
		nodes = append(nodes, n)
	}
	nodes[0] = head
	s := views.StatusAt(&runstatus.Status{Nodes: append(nodes, runstatus.Node{Key: "sign-in:s", Kind: runstatus.KindSignIn})}, runstatus.DetailGraph, views.Hiding{})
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
		if a.Kind == runstatus.KindRemote && math.Abs(from(a.Drawn)-ring) > 0.001 {
			t.Fatalf("%s is off the first ring: %v from the head, not %v", a.Key, from(a.Drawn), ring)
		}
		if a.Kind == runstatus.KindSignIn && from(a.Drawn) < ring+g.IconSize {
			t.Fatalf("what the remotes need isn't on a ring further out: %v from the head", from(a.Drawn))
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
		{Key: "core", Kind: runstatus.KindCore, Below: []string{"gatherer:g", "plugin:p"}},
		{Key: "gatherer:g", Kind: runstatus.KindGatherer, Below: []string{"plugin:p", "reactor:r"}},
		{Key: "reactor:r", Kind: runstatus.KindStatusReactor, Below: []string{"permission:x", "gatherer:g"}},
		{Key: "plugin:p", Kind: runstatus.KindPlugin},
		{Key: "permission:x", Kind: runstatus.KindPermission},
	}}, runstatus.DetailGraph, views.Hiding{})
	var edges []string
	for _, e := range s.Nodes[0].Drawn.Edges {
		edges = append(edges, e.To)
	}
	if fmt.Sprint(edges) != "[plugin:p permission:x]" || s.Nodes[1].Drawn != nil || s.Nodes[2].Drawn != nil {
		t.Fatalf("with gatherers and reactors hidden, the app's edges go to %v", edges)
	}
}

func TestTheHeadsKindIsNeverHidden(t *testing.T) {
	s := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{
		{Key: "plugin:a", Kind: runstatus.KindPlugin, Below: []string{"plugin:b"}},
		{Key: "plugin:b", Kind: runstatus.KindPlugin},
	}}, runstatus.DetailGraph, views.Hiding{Hide: []string{"plugin"}})
	if s.Nodes[1].Drawn == nil || len(s.Graph.Legend) != 1 || s.Graph.Legend[0].Word != "" || !s.Graph.Legend[0].Shown {
		t.Fatalf("hiding the head's kind draws %+v with the legend %+v", s.Nodes[1].Drawn, s.Graph.Legend)
	}
}
