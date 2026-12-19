package views

import (
	"maps"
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
	curveStep    = 12.0
)

var graphWords = map[runstatus.Kind]runstatus.GraphKind{
	runstatus.KindAutomation:    {Title: edge.Title, Icon: edge.IconClock},
	runstatus.KindStream:        {Title: "Stream", Icon: edge.IconWave},
	runstatus.KindGatherer:      {Title: "Gatherer", Icon: edge.IconSearch},
	runstatus.KindChore:         {Title: "Chore", Icon: edge.IconGear},
	runstatus.KindReactor:       {Title: "Reactor", Icon: edge.IconEye},
	runstatus.KindSignIn:        {Title: "Sign-in", Icon: edge.IconKey},
	runstatus.KindPlugin:        {Title: "Plugin", Icon: edge.IconPlug},
	runstatus.KindPermission:    {Title: "Permission", Icon: edge.IconLock},
	runstatus.KindApp:           {Title: "App", Icon: edge.IconWindow},
	runstatus.KindRemote:        {Title: "Remote", Icon: edge.IconServer},
	runstatus.KindMCPConnection: {Title: "MCP connection", Icon: edge.IconLink},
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
	rows := map[string]runstatus.Point{nodes[0].Key: {}}
	for _, n := range laid.Nodes {
		rows[n.ID] = runstatus.Point{X: n.X + n.W/2, Y: n.Y + n.H/2}
	}
	routes := map[[2]string][]runstatus.Point{}
	for _, e := range laid.Edges {
		route := []runstatus.Point{rows[e.FromID]}
		for _, p := range e.Points[1 : len(e.Points)-1] {
			route = append(route, runstatus.Point{X: p[0], Y: p[1]})
		}
		routes[[2]string{e.FromID, e.ToID}] = append(route, rows[e.ToID])
	}
	return framed(ringed(rows, routes))
}

type rings struct {
	layers, radii []float64
	left, turn    float64
}

func newRings(rows map[string]runstatus.Point, routes map[[2]string][]runstatus.Point) rings {
	byLayer := map[float64][]float64{}
	left, right := math.Inf(1), math.Inf(-1)
	for _, p := range rows {
		byLayer[p.Y] = append(byLayer[p.Y], p.X)
		left, right = min(left, p.X), max(right, p.X)
	}
	for _, route := range routes {
		for _, p := range route {
			left, right = min(left, p.X), max(right, p.X)
		}
	}
	r := rings{layers: slices.Sorted(maps.Keys(byLayer)), left: left, turn: right - left + iconSize + iconSpacing}
	for i, y := range r.layers {
		if i == 0 {
			r.radii = append(r.radii, 0)
			continue
		}
		radius := r.radii[i-1] + iconSize + layerSpacing
		xs := slices.Sorted(slices.Values(byLayer[y]))
		for j := range xs {
			gap := r.turn - (xs[len(xs)-1] - xs[0])
			if j > 0 {
				gap = xs[j] - xs[j-1]
			}
			if angle := 2 * math.Pi * gap / r.turn; len(xs) > 1 && angle < math.Pi {
				radius = max(radius, (iconSize+iconSpacing)/(2*math.Sin(angle/2)))
			}
		}
		r.radii = append(r.radii, radius)
	}
	return r
}

func (r rings) radius(y float64) float64 {
	i, _ := slices.BinarySearch(r.layers, y)
	switch {
	case i == 0:
		return r.radii[0]
	case i == len(r.layers):
		return r.radii[i-1]
	}
	share := (y - r.layers[i-1]) / (r.layers[i] - r.layers[i-1])
	return r.radii[i-1] + share*(r.radii[i]-r.radii[i-1])
}

func (r rings) round(p runstatus.Point) runstatus.Point {
	angle, radius := 2*math.Pi*(p.X-r.left)/r.turn-math.Pi/2, r.radius(p.Y)
	return runstatus.Point{X: radius * math.Cos(angle), Y: radius * math.Sin(angle)}
}

func (r rings) curve(route []runstatus.Point) []runstatus.Point {
	route = slices.Clone(route)
	if r.radius(route[0].Y) == 0 {
		route[0].X = route[1].X
	}
	curve := []runstatus.Point{r.round(route[0])}
	for i := 1; i < len(route); i++ {
		from, to := route[i-1], route[i]
		end := r.round(to)
		last := curve[len(curve)-1]
		steps := 1
		if from.X != to.X {
			steps = max(1, int(math.Ceil(math.Hypot(end.X-last.X, end.Y-last.Y)/curveStep)))
		}
		for s := 1; s <= steps; s++ {
			share := float64(s) / float64(steps)
			curve = append(curve, r.round(runstatus.Point{X: from.X + share*(to.X-from.X), Y: from.Y + share*(to.Y-from.Y)}))
		}
	}
	return curve
}

func ringed(rows map[string]runstatus.Point, routes map[[2]string][]runstatus.Point) (map[string]runstatus.Point, map[[2]string][]runstatus.Point) {
	r := newRings(rows, routes)
	at := map[string]runstatus.Point{}
	for k, p := range rows {
		at[k] = r.round(p)
	}
	curves := map[[2]string][]runstatus.Point{}
	for k, route := range routes {
		curves[k] = r.curve(route)
	}
	return at, curves
}

func framed(at map[string]runstatus.Point, routes map[[2]string][]runstatus.Point) drawing {
	var reach runstatus.Point
	for _, p := range at {
		reach.X, reach.Y = max(reach.X, math.Abs(p.X)+iconSize/2), max(reach.Y, math.Abs(p.Y)+iconSize/2)
	}
	for _, route := range routes {
		for _, p := range route {
			reach.X, reach.Y = max(reach.X, math.Abs(p.X)), max(reach.Y, math.Abs(p.Y))
		}
	}
	moved := func(p runstatus.Point) runstatus.Point { return runstatus.Point{X: p.X + reach.X, Y: p.Y + reach.Y} }
	d := drawing{at: map[string]runstatus.Point{}, routes: map[[2]string][]runstatus.Point{}, width: 2 * reach.X, height: 2 * reach.Y}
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
