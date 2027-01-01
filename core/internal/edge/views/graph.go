package views

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/nulab/autog"
	"github.com/nulab/autog/graph"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/tenths"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	iconSize     = 32.0
	iconSpacing  = 24.0
	layerSpacing = 64.0
	curveStep    = 12.0
)

var (
	otherInternal = runstatus.GraphKind{Title: "Internal", Icon: edge.IconCircle}

	graphViews = []runstatus.GraphView{
		graphView("Relies on", edge.IconGraph, runstatus.DetailGraph),
		graphView(edge.Titles, edge.IconBolt, runstatus.DetailAutomations),
		graphView("Evaluators", edge.IconSliders, runstatus.DetailEvaluators),
		graphView("Control loops", edge.IconLoop, runstatus.DetailLoops),
	}
)

var nodeKinds = map[string]runstatus.GraphKind{
	automationPrefix: {Title: edge.Title, Icon: edge.IconClock},
	"stream":         {Title: "Stream", Icon: edge.IconWave},
	"tool":           {Title: "Tool", Icon: edge.IconWrench},
	"sign-in":        {Title: "Sign-in", Icon: edge.IconKey},
	"plugin":         {Title: "Plugin", Icon: edge.IconPlug},
	"dataset":        {Title: "Dataset", Icon: edge.IconDatabase},
	"permission":     {Title: "Permission", Icon: edge.IconLock},
	"app":            {Title: "App", Icon: edge.IconWindow},
	remotePrefix:     {Title: "Remote", Icon: edge.IconServer},
	providerPrefix:   {Title: "Provider", Icon: edge.IconServer},
	historyPrefix:    {Title: "History", Icon: edge.IconClock},
}

var manyRelyOn = map[string]runstatus.GraphKind{
	"stream:what's asked for": nodeKinds["stream"],
}

const (
	headKey          = "core"
	automationPrefix = "automation"
	remotePrefix     = "remote"
	providerPrefix   = "provider"
	historyPrefix    = "history"
)

func kindOf(key string) runstatus.GraphKind {
	if k, many := manyRelyOn[key]; many {
		return k
	}
	prefix, _, ok := strings.Cut(key, ":")
	if k, known := nodeKinds[prefix]; ok && known {
		return k
	}
	return otherInternal
}

func isOfKind(key, prefix string) bool { return strings.HasPrefix(key, prefix+":") }

func drawnKind(n runstatus.Node) runstatus.GraphKind {
	if n.Key == headKey {
		return runstatus.GraphKind{Title: product.Name, Icon: edge.IconHome}
	}
	if w, ok := shownWords[n.Target.Section]; ok && isOfKind(n.Key, automationPrefix) {
		return runstatus.GraphKind{Title: w.SectionTitle, Icon: w.Icon}
	}
	return kindOf(n.Key)
}

func groupsBelowHead(nodes []runstatus.Node) map[string]legendGroup {
	groups, internal := map[string]legendGroup{}, leftWithoutWhatsInstalled(nodes)
	for _, n := range nodes[1:] {
		_, many := manyRelyOn[n.Key]
		many = many || isOfKind(n.Key, providerPrefix)
		switch {
		case insideRemote(n):
		case isOfKind(n.Key, automationPrefix):
			groups[n.Key] = automationGroup
		case many:
			groups[n.Key] = sharedGroup
		case isOfKind(n.Key, remotePrefix):
			groups[n.Key] = remoteGroup
		case internal[n.Key], isOfKind(n.Key, historyPrefix):
			groups[n.Key] = internalGroup
		default:
			groups[n.Key] = automationGroup
		}
	}
	return groups
}

func leftWithoutWhatsInstalled(nodes []runstatus.Node) map[string]bool {
	left, called := map[string]bool{}, byKey(nodes)
	var reach func(key string)
	reach = func(key string) {
		n := called[key]
		if left[key] || n.UserDefined {
			return
		}
		left[key] = true
		for _, b := range n.Below {
			reach(b)
		}
	}
	reach(nodes[0].Key)
	return left
}

func byKey(nodes []runstatus.Node) map[string]runstatus.Node {
	called := map[string]runstatus.Node{}
	for _, n := range nodes {
		called[n.Key] = n
	}
	return called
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
	called, through := byKey(nodes), map[string][]string{}
	var reach func(key string) []string
	reach = func(key string) []string {
		if drawn, ok := through[key]; ok {
			return drawn
		}
		through[key] = nil
		var drawn []string
		for _, b := range called[key].Below {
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
		through[key] = drawn
		return drawn
	}
	below := map[string][]string{}
	for _, n := range nodes {
		if !hidden[n.Key] {
			below[n.Key] = reach(n.Key)
		}
	}
	return below
}

type lastLayout struct {
	keys  []string
	below map[string][]string
	drawing
}

func (l *lastLayout) of(keys []string, below map[string][]string) drawing {
	if !slices.Equal(keys, l.keys) || !maps.EqualFunc(below, l.below, slices.Equal) {
		*l = lastLayout{keys, below, laidOut(keys, below)}
	}
	return l.drawing
}

func laidOut(keys []string, below map[string][]string) drawing {
	hubs, apart := hubsOf(keys, below)
	var edges [][]string
	var straight [][2]string
	for _, key := range keys {
		for _, b := range below[key] {
			if apart[key] || apart[b] {
				straight = append(straight, [2]string{key, b})
			} else {
				edges = append(edges, []string{key, b})
			}
		}
	}
	laid := autog.Layout(graph.EdgeSlice(edges),
		autog.WithNodeFixedSize(iconSize, iconSize), autog.WithNodeSpacing(iconSpacing), autog.WithLayerSpacing(layerSpacing),
		autog.WithPositioning(autog.PositioningBrandesKoepf))
	rows := map[string]runstatus.Point{keys[0]: {}}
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
	r := newRings(rows, routes, hubs)
	at, curves := r.ringed(rows, routes)
	r.hubbed(hubs, at)
	for _, e := range straight {
		curves[e] = clipped([]runstatus.Point{at[e[0]], at[e[1]]})
	}
	return framed(at, curves)
}

type rings struct {
	layers, radii []float64
	left, turn    float64
}

func newRings(rows map[string]runstatus.Point, routes map[[2]string][]runstatus.Point, hubs []hub) rings {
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
	for _, h := range hubs {
		r.turn += h.spread
	}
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

func (r rings) ringed(rows map[string]runstatus.Point, routes map[[2]string][]runstatus.Point) (map[string]runstatus.Point, map[[2]string][]runstatus.Point) {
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
	moved := func(p runstatus.Point) runstatus.Point { return tenths.Point(p.X-low.X, p.Y-low.Y) }
	d := drawing{at: map[string]runstatus.Point{}, routes: map[[2]string][]runstatus.Point{}, width: tenths.Of(high.X - low.X), height: tenths.Of(high.Y - low.Y)}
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

func graphView(title, icon string, detail runstatus.Detail) runstatus.GraphView {
	return runstatus.GraphView{GraphKind: runstatus.GraphKind{Title: title, Icon: icon}, Detail: detail, DrawnForARoom: detail.DrawnForARoom()}
}

func viewsWith(devMode *bool) []runstatus.GraphView {
	switch {
	case devMode == nil:
		return []runstatus.GraphView{}
	case *devMode:
		return graphViews
	}
	return slices.DeleteFunc(slices.Clone(graphViews), func(v runstatus.GraphView) bool { return v.Detail.ShowsHowItWorks() })
}

func draw(s *runstatus.Status, h HowDrawn, last *lastLayout) {
	if len(s.Nodes) == 0 {
		return
	}
	groups := groupsBelowHead(s.Nodes)
	hiding := h.of(runstatus.DetailGraph)
	hidden := hiding.hidden(s.Nodes, groups)
	below := drawnBelow(s.Nodes, hidden)
	var keys []string
	for _, n := range s.Nodes {
		if !hidden[n.Key] {
			keys = append(keys, n.Key)
		}
	}
	d := last.of(keys, below)
	s.Graph = &runstatus.Graph{IconSize: iconSize, Width: d.width, Height: d.height, Legend: hiding.legend(groups)}
	for i, n := range s.Nodes {
		if !hidden[n.Key] {
			s.Nodes[i].Drawn = drawnNode(n, d, below[n.Key])
			s.Nodes[i].Drawn.Group = groups[n.Key].word
		}
	}
}

func drawnNode(n runstatus.Node, d drawing, below []string) *runstatus.Drawn {
	kind := drawnKind(n)
	drawn := &runstatus.Drawn{Key: n.Key, GraphKind: kind, X: d.at[n.Key].X, Y: d.at[n.Key].Y, Label: kind.Title, Summary: n.Summary, Opens: nodeOpens(n)}
	if n.Name != "" {
		drawn.Label += " · " + n.Name
	}
	for _, b := range below {
		drawn.Edges = append(drawn.Edges, runstatus.Edge{To: b, Points: d.routes[[2]string{n.Key, b}]})
	}
	return drawn
}
