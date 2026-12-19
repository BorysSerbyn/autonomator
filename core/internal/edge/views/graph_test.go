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
		s := views.StatusAt(&runstatus.Status{Nodes: []runstatus.Node{{Key: string(kind), Kind: kind}}}, runstatus.DetailGraph)
		if d := s.Nodes[0].Drawn; d == nil || d.Title == "" || d.Icon == "" {
			t.Errorf("%s is drawn as %+v", kind, d)
		}
	}
}

func TestALongFirstRingIsDrawnRoundWithNothingOverlapping(t *testing.T) {
	head := runstatus.Node{Key: "core", Kind: runstatus.KindCore}
	nodes := []runstatus.Node{{}}
	for i := range 80 {
		key := fmt.Sprintf("remote:r%d", i)
		head.Below = append(head.Below, key)
		nodes = append(nodes, runstatus.Node{Key: key, Kind: runstatus.KindRemote, Name: key, Below: []string{"sign-in:s"}})
	}
	nodes[0] = head
	s := views.StatusAt(&runstatus.Status{Nodes: append(nodes, runstatus.Node{Key: "sign-in:s", Kind: runstatus.KindSignIn})}, runstatus.DetailGraph)
	g := s.Graph
	if g.Width > 1.2*g.Height || g.Height > 1.2*g.Width || s.Nodes[0].Drawn.X != g.Width/2 || s.Nodes[0].Drawn.Y != g.Height/2 {
		t.Fatalf("80 nodes under the head draw %vx%v, the head at %v,%v", g.Width, g.Height, s.Nodes[0].Drawn.X, s.Nodes[0].Drawn.Y)
	}
	for i, a := range s.Nodes {
		for _, b := range s.Nodes[i+1:] {
			if math.Hypot(a.Drawn.X-b.Drawn.X, a.Drawn.Y-b.Drawn.Y) < g.IconSize {
				t.Fatalf("%s overlaps %s", a.Key, b.Key)
			}
		}
	}
}
