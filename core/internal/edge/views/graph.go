package views

import (
	"math"
	"slices"

	"github.com/nulab/autog"
	"github.com/nulab/autog/graph"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	iconSize     = 32.0
	iconSpacing  = 24.0
	layerSpacing = 64.0
)

var graphWords = map[runstatus.Kind]runstatus.GraphKind{
	runstatus.KindAutomation:    {Title: edge.Title, Icon: edge.IconClock},
	runstatus.KindStream:        {Title: "Stream", Icon: edge.IconWave},
	runstatus.KindGatherer:      {Title: "Gatherer", Icon: edge.IconSearch},
	runstatus.KindReactor:       {Title: "Status reactor", Icon: edge.IconEye},
	runstatus.KindSignIn:        {Title: "Sign-in", Icon: edge.IconKey},
	runstatus.KindPlugin:        {Title: "Plugin", Icon: edge.IconPlug},
	runstatus.KindPermission:    {Title: "Permission", Icon: edge.IconLock},
	runstatus.KindApp:           {Title: "App", Icon: edge.IconWindow},
	runstatus.KindRemote:        {Title: "Remote", Icon: edge.IconServer},
	runstatus.KindMCPConnection: {Title: "MCP connection", Icon: edge.IconLink},
	runstatus.KindUpdate:        {Title: "Update", Icon: edge.IconGear},
	runstatus.KindHistory:       {Title: "Run history", Icon: edge.IconHistory},
}

func graphKind(n runstatus.Node) runstatus.GraphKind {
	switch n.Kind {
	case runstatus.KindCore:
		return runstatus.GraphKind{Title: product.Name, Icon: edge.IconHome}
	case runstatus.KindAutomation:
		if w, ok := shownWords[n.Target.Section]; ok {
			return runstatus.GraphKind{Title: w.SectionTitle, Icon: w.Icon}
		}
	}
	return graphWords[n.Kind]
}

func nodeSummary(s *runstatus.Status, n runstatus.Node) string {
	switch n.Kind {
	case runstatus.KindAutomation:
		if i := slices.IndexFunc(s.Entries, func(e runstatus.Entry) bool { return e.Remote == "" && e.Name == n.Name }); i >= 0 {
			return s.Entries[i].Summary
		}
	case runstatus.KindRemote:
		if i := slices.IndexFunc(s.Remotes, func(r runstatus.Remote) bool { return r.Name == n.Name }); i >= 0 {
			return s.Remotes[i].Text
		}
	}
	for _, p := range n.Problems {
		if p.Health == n.Health {
			return p.Text
		}
	}
	if n.Health == runstatus.HealthNone {
		return "Off"
	}
	return "All good"
}

func nodeOpens(n runstatus.Node) *runstatus.Target {
	if n.Target.Action == "show-app" {
		return nil
	}
	return &n.Target
}

type drawing struct {
	at            map[string]runstatus.Point
	routes        map[[2]string][]runstatus.Point
	width, height float64
}

func laidOut(nodes []runstatus.Node) drawing {
	var edges [][]string
	for _, n := range nodes {
		for _, b := range n.Below {
			edges = append(edges, []string{n.Key, b})
		}
	}
	laid := autog.Layout(graph.EdgeSlice(edges),
		autog.WithNodeFixedSize(iconSize, iconSize), autog.WithNodeSpacing(iconSpacing), autog.WithLayerSpacing(layerSpacing),
		autog.WithPositioning(autog.PositioningBrandesKoepf))
	at := map[string]runstatus.Point{nodes[0].Key: {}}
	for _, n := range laid.Nodes {
		at[n.ID] = runstatus.Point{X: n.X + n.W/2, Y: n.Y + n.H/2}
	}
	routes := map[[2]string][]runstatus.Point{}
	for _, e := range laid.Edges {
		route := make([]runstatus.Point, len(e.Points))
		for i, p := range e.Points {
			route[i] = runstatus.Point{X: p[0], Y: p[1]}
		}
		routes[[2]string{e.FromID, e.ToID}] = route
	}
	return framed(at, routes)
}

func framed(at map[string]runstatus.Point, routes map[[2]string][]runstatus.Point) drawing {
	low, high := runstatus.Point{X: math.Inf(1), Y: math.Inf(1)}, runstatus.Point{X: math.Inf(-1), Y: math.Inf(-1)}
	reach := func(p runstatus.Point, margin float64) {
		low.X, low.Y = min(low.X, p.X-margin), min(low.Y, p.Y-margin)
		high.X, high.Y = max(high.X, p.X+margin), max(high.Y, p.Y+margin)
	}
	for _, p := range at {
		reach(p, iconSize/2)
	}
	for _, route := range routes {
		for _, p := range route {
			reach(p, 0)
		}
	}
	moved := func(p runstatus.Point) runstatus.Point { return runstatus.Point{X: p.X - low.X, Y: p.Y - low.Y} }
	d := drawing{at: map[string]runstatus.Point{}, routes: map[[2]string][]runstatus.Point{}, width: high.X - low.X, height: high.Y - low.Y}
	for k, p := range at {
		d.at[k] = moved(p)
	}
	for k, route := range routes {
		for _, p := range route {
			d.routes[k] = append(d.routes[k], moved(p))
		}
	}
	return d
}

func draw(s *runstatus.Status) {
	if len(s.Nodes) == 0 {
		return
	}
	d := laidOut(s.Nodes)
	s.Graph = &runstatus.Graph{IconSize: iconSize, Width: d.width, Height: d.height}
	for i, n := range s.Nodes {
		kind := graphKind(n)
		if !slices.Contains(s.Graph.Legend, kind) {
			s.Graph.Legend = append(s.Graph.Legend, kind)
		}
		drawn := &runstatus.Drawn{GraphKind: kind, X: d.at[n.Key].X, Y: d.at[n.Key].Y, Label: kind.Title, Summary: nodeSummary(s, n), Opens: nodeOpens(n)}
		if n.Name != "" {
			drawn.Label += " · " + n.Name
		}
		for _, b := range n.Below {
			drawn.Edges = append(drawn.Edges, runstatus.Edge{To: b, Points: d.routes[[2]string{n.Key, b}]})
		}
		s.Nodes[i].Drawn = drawn
	}
}
