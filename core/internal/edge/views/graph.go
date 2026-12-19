package views

import (
	"cmp"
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

func graphKinds() map[string]runstatus.GraphKind {
	return map[string]runstatus.GraphKind{
		"core":           {Title: product.Name, Icon: "home"},
		edge.ClockNouns:  {Title: edge.ClockTitle, Icon: edge.IconClock},
		edge.EventNouns:  {Title: edge.EventTitle, Icon: edge.IconBolt},
		"stream":         {Title: "Stream", Icon: "wave"},
		"gatherer":       {Title: "Gatherer", Icon: "search"},
		"chore":          {Title: "Chore", Icon: edge.IconGear},
		"reactor":        {Title: "Reactor", Icon: "eye"},
		"sign-in":        {Title: "Sign-in", Icon: "key"},
		"plugin":         {Title: "Plugin", Icon: "plug"},
		"permission":     {Title: "Permission", Icon: "lock"},
		"app":            {Title: "App", Icon: "window"},
		"remote":         {Title: "Remote", Icon: "server"},
		"mcp connection": {Title: "MCP connection", Icon: "link"},
	}
}

func graphKind(n runstatus.Node, kinds map[string]runstatus.GraphKind) runstatus.GraphKind {
	if k, ok := kinds[cmp.Or(n.Target.Section, n.Kind)]; ok {
		return k
	}
	return runstatus.GraphKind{Title: n.Kind, Icon: "circle"}
}

func nodeSummary(s *runstatus.Status, n runstatus.Node) string {
	if i := slices.IndexFunc(s.Entries, func(e runstatus.Entry) bool { return n.Kind == "automation" && e.Remote == "" && e.Name == n.Name }); i >= 0 {
		return s.Entries[i].Summary
	}
	if i := slices.IndexFunc(s.Remotes, func(r runstatus.Remote) bool { return n.Kind == "remote" && r.Name == n.Name }); i >= 0 {
		return s.Remotes[i].Text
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

type laidOut struct {
	at     map[string]runstatus.Point
	routes map[[2]string][]runstatus.Point
}

func layOut(nodes []runstatus.Node) laidOut {
	var edges [][]string
	for _, n := range nodes {
		for _, b := range n.Below {
			edges = append(edges, []string{n.Key, b})
		}
	}
	laid := autog.Layout(graph.EdgeSlice(edges),
		autog.WithNodeFixedSize(iconSize, iconSize), autog.WithNodeSpacing(iconSpacing), autog.WithLayerSpacing(layerSpacing),
		autog.WithPositioning(autog.PositioningBrandesKoepf))
	out := laidOut{at: map[string]runstatus.Point{}, routes: map[[2]string][]runstatus.Point{}}
	for _, n := range laid.Nodes {
		out.at[n.ID] = runstatus.Point{X: n.X + n.W/2, Y: n.Y + n.H/2}
	}
	for _, e := range laid.Edges {
		route := make([]runstatus.Point, len(e.Points))
		for i, p := range e.Points {
			route[i] = runstatus.Point{X: p[0], Y: p[1]}
		}
		out.routes[[2]string{e.FromID, e.ToID}] = route
	}
	return out
}

func (l laidOut) shifted() (width, height float64) {
	low, high := runstatus.Point{X: math.Inf(1), Y: math.Inf(1)}, runstatus.Point{X: math.Inf(-1), Y: math.Inf(-1)}
	reach := func(p runstatus.Point, margin float64) {
		low.X, low.Y = min(low.X, p.X-margin), min(low.Y, p.Y-margin)
		high.X, high.Y = max(high.X, p.X+margin), max(high.Y, p.Y+margin)
	}
	for _, p := range l.at {
		reach(p, iconSize/2)
	}
	for _, route := range l.routes {
		for _, p := range route {
			reach(p, 0)
		}
	}
	shift := func(p *runstatus.Point) { p.X, p.Y = p.X-low.X, p.Y-low.Y }
	for k, p := range l.at {
		shift(&p)
		l.at[k] = p
	}
	for _, route := range l.routes {
		for i := range route {
			shift(&route[i])
		}
	}
	return high.X - low.X, high.Y - low.Y
}

func draw(s *runstatus.Status) {
	if len(s.Nodes) == 0 {
		return
	}
	l := layOut(s.Nodes)
	if _, ok := l.at[s.Nodes[0].Key]; !ok {
		l.at[s.Nodes[0].Key] = runstatus.Point{}
	}
	s.Graph = &runstatus.Graph{IconSize: iconSize}
	s.Graph.Width, s.Graph.Height = l.shifted()
	kinds := graphKinds()
	for i, n := range s.Nodes {
		kind := graphKind(n, kinds)
		if !slices.Contains(s.Graph.Legend, kind) {
			s.Graph.Legend = append(s.Graph.Legend, kind)
		}
		d := &runstatus.Drawn{GraphKind: kind, X: l.at[n.Key].X, Y: l.at[n.Key].Y, Label: kind.Title, Summary: nodeSummary(s, n)}
		if n.Name != "" {
			d.Label += " · " + n.Name
		}
		for _, b := range n.Below {
			d.Edges = append(d.Edges, runstatus.Edge{To: b, Points: l.routes[[2]string{n.Key, b}]})
		}
		s.Nodes[i].Drawn = d
	}
}
