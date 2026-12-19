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
	runstatus.KindStatusReactor: {Title: "Status reactor", Icon: edge.IconEye},
	runstatus.KindSignIn:        {Title: "Sign-in", Icon: edge.IconKey},
	runstatus.KindPlugin:        {Title: "Plugin", Icon: edge.IconPlug},
	runstatus.KindPermission:    {Title: "Permission", Icon: edge.IconLock},
	runstatus.KindApp:           {Title: "App", Icon: edge.IconWindow},
	runstatus.KindRemote:        {Title: "Remote", Icon: edge.IconServer},
	runstatus.KindMCPConnection: {Title: "MCP connection", Icon: edge.IconLink},
	runstatus.KindUpdate:        {Title: "Update", Icon: edge.IconGear},
	runstatus.KindHistory:       {Title: "Run history", Icon: edge.IconHistory},
}

func graphKind(n runstatus.Node) (runstatus.GraphKind, string) {
	switch n.Kind {
	case runstatus.KindCore:
		return runstatus.GraphKind{Title: product.Name, Icon: edge.IconHome}, string(n.Kind)
	case runstatus.KindAutomation:
		if w, ok := shownWords[n.Target.Section]; ok {
			return runstatus.GraphKind{Title: w.SectionTitle, Icon: w.Icon}, w.Noun
		}
	}
	return graphWords[n.Kind], string(n.Kind)
}

var HiddenByDefault = []string{string(runstatus.KindGatherer), string(runstatus.KindStatusReactor)}

type Hiding struct{ Hide, Show []string }

func (h Hiding) hides(word string) bool {
	return slices.Contains(h.Hide, word) || slices.Contains(HiddenByDefault, word) && !slices.Contains(h.Show, word)
}

func GraphKindWords() []string {
	var words []string
	for _, k := range runstatus.Kinds {
		words = append(words, string(k))
	}
	for _, w := range shownWords {
		words = append(words, w.Noun)
	}
	return slices.Sorted(slices.Values(words))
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

func drawnBelow(nodes []runstatus.Node, hidden map[string]bool) map[string][]string {
	byKey := map[string]runstatus.Node{}
	for _, n := range nodes {
		byKey[n.Key] = n
	}
	below := map[string][]string{}
	var reach func(key string) []string
	reach = func(key string) []string {
		if drawn, ok := below[key]; ok {
			return drawn
		}
		var drawn []string
		for _, b := range byKey[key].Below {
			next := []string{b}
			if hidden[b] {
				next = reach(b)
			}
			for _, k := range next {
				if !slices.Contains(drawn, k) {
					drawn = append(drawn, k)
				}
			}
		}
		below[key] = drawn
		return drawn
	}
	for _, n := range nodes {
		reach(n.Key)
	}
	return below
}

func laidOut(head string, edges [][]string) drawing {
	laid := autog.Layout(graph.EdgeSlice(edges),
		autog.WithNodeFixedSize(iconSize, iconSize), autog.WithNodeSpacing(iconSpacing), autog.WithLayerSpacing(layerSpacing),
		autog.WithPositioning(autog.PositioningBrandesKoepf))
	rows := map[string]runstatus.Point{head: {}}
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
	r := rings{layers: slices.Sorted(maps.Keys(byLayer)), radii: []float64{0}, left: left, turn: right - left + iconSize + iconSpacing}
	for _, y := range r.layers[1:] {
		radius := r.radii[len(r.radii)-1] + iconSize + layerSpacing
		xs := slices.Sorted(slices.Values(byLayer[y]))
		for j := range xs {
			gap := r.turn - (xs[len(xs)-1] - xs[0])
			if j > 0 {
				gap = xs[j] - xs[j-1]
			}
			if angle := 2 * math.Pi * gap / r.turn; angle < math.Pi {
				radius = max(radius, (iconSize+iconSpacing)/(2*math.Sin(angle/2)))
			}
		}
		r.radii = append(r.radii, radius)
	}
	return r
}

func (r rings) radius(y float64) float64 {
	i, _ := slices.BinarySearch(r.layers, y)
	if i == 0 {
		return r.radii[0]
	}
	share := (y - r.layers[i-1]) / (r.layers[i] - r.layers[i-1])
	return r.radii[i-1] + share*(r.radii[i]-r.radii[i-1])
}

func (r rings) angle(x float64) float64 { return 2*math.Pi*(x-r.left)/r.turn - math.Pi/2 }

func (r rings) bent(p runstatus.Point) runstatus.Point {
	angle, radius := r.angle(p.X), r.radius(p.Y)
	return runstatus.Point{X: radius * math.Cos(angle), Y: radius * math.Sin(angle)}
}

func (r rings) curve(route []runstatus.Point) []runstatus.Point {
	curve := []runstatus.Point{r.bent(route[0])}
	for i := 1; i < len(route); i++ {
		from, to := route[i-1], route[i]
		steps := 1
		if inner := r.radius(from.Y); inner > 0 && from.X != to.X {
			sweep := math.Abs(r.angle(to.X)-r.angle(from.X)) * max(inner, r.radius(to.Y))
			steps = int(math.Ceil((sweep + math.Abs(r.radius(to.Y)-inner)) / curveStep))
		}
		for s := 1; s <= steps; s++ {
			share := float64(s) / float64(steps)
			curve = append(curve, r.bent(runstatus.Point{X: from.X + share*(to.X-from.X), Y: from.Y + share*(to.Y-from.Y)}))
		}
	}
	return clipped(curve)
}

func clipped(curve []runstatus.Point) []runstatus.Point {
	from, to := curve[0], curve[len(curve)-1]
	start, end := 0, len(curve)-1
	for start < end-1 && within(curve[start+1], from) {
		start++
	}
	for end > start+1 && within(curve[end-1], to) {
		end--
	}
	clipped := slices.Clone(curve[start : end+1])
	clipped[0] = leaving(from, clipped[1])
	clipped[len(clipped)-1] = leaving(to, clipped[len(clipped)-2])
	return clipped
}

func within(p, centre runstatus.Point) bool {
	return math.Hypot(p.X-centre.X, p.Y-centre.Y) <= iconSize/2
}

func leaving(centre, towards runstatus.Point) runstatus.Point {
	d := math.Hypot(towards.X-centre.X, towards.Y-centre.Y)
	return runstatus.Point{X: centre.X + (towards.X-centre.X)*iconSize/2/d, Y: centre.Y + (towards.Y-centre.Y)*iconSize/2/d}
}

func ringed(rows map[string]runstatus.Point, routes map[[2]string][]runstatus.Point) (map[string]runstatus.Point, map[[2]string][]runstatus.Point) {
	r := newRings(rows, routes)
	at := map[string]runstatus.Point{}
	for k, p := range rows {
		at[k] = r.bent(p)
	}
	curves := map[[2]string][]runstatus.Point{}
	for k, route := range routes {
		curves[k] = r.curve(route)
	}
	return at, curves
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

func draw(s *runstatus.Status, h Hiding) {
	if len(s.Nodes) == 0 {
		return
	}
	s.Graph = &runstatus.Graph{IconSize: iconSize}
	kinds, hidden := make([]runstatus.GraphKind, len(s.Nodes)), map[string]bool{}
	for i, n := range s.Nodes {
		kind, word := graphKind(n)
		kinds[i], hidden[n.Key] = kind, i > 0 && h.hides(word)
		at := slices.IndexFunc(s.Graph.Legend, func(k runstatus.LegendKind) bool { return k.GraphKind == kind })
		if at < 0 {
			s.Graph.Legend, at = append(s.Graph.Legend, runstatus.LegendKind{GraphKind: kind, Shown: true}), len(s.Graph.Legend)
		}
		if i > 0 {
			s.Graph.Legend[at].Hide, s.Graph.Legend[at].Shown = word, !hidden[n.Key]
		}
	}
	below := drawnBelow(s.Nodes, hidden)
	var edges [][]string
	for _, n := range s.Nodes {
		if !hidden[n.Key] {
			for _, b := range below[n.Key] {
				edges = append(edges, []string{n.Key, b})
			}
		}
	}
	d := laidOut(s.Nodes[0].Key, edges)
	s.Graph.Width, s.Graph.Height = d.width, d.height
	for i, n := range s.Nodes {
		if hidden[n.Key] {
			continue
		}
		drawn := &runstatus.Drawn{GraphKind: kinds[i], X: d.at[n.Key].X, Y: d.at[n.Key].Y, Label: kinds[i].Title, Summary: nodeSummary(s, n), Opens: nodeOpens(n)}
		if n.Name != "" {
			drawn.Label += " · " + n.Name
		}
		for _, b := range below[n.Key] {
			drawn.Edges = append(drawn.Edges, runstatus.Edge{To: b, Points: d.routes[[2]string{n.Key, b}]})
		}
		s.Nodes[i].Drawn = drawn
	}
}
