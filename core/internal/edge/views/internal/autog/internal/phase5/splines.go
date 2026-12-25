package phase5

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/geom"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"
	imonitor "github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/monitor"
)

func execSplines(g *graph.DGraph, routes []routableEdge) {
	for _, e := range routes {
		imonitor.Log("spline", e)

		rects := buildRects(g, e)

		for _, r := range rects {
			imonitor.Log("rect", r)
		}

		start := geom.P{X: e.From.X + e.From.W/2, Y: e.From.Y + e.From.H}
		end := geom.P{X: e.To.X + e.To.W/2, Y: e.To.Y}

		imonitor.Log("shortest-start", start)
		imonitor.Log("shortest-end", end)
		for _, n := range e.ns {
			imonitor.Log("route-node", n)
		}

		path := geom.Shortest(start, end, rects)
		// remember the order of the elements in the path slice is from end to start

		// with only two points the path is a straight line
		// in this case we can skip spline fitting because it would result in a straight segment
		// instead apply a heuristic to slide the control points just a little
		// to draw the edge as a gentle curve
		if len(path) == 2 {
			e.Points = geom.MakeSpline(start, end).Float64Slice()
			continue
		}

		poly := geom.MergeRects(rects)
		ctrls := geom.FitSpline(path, geom.P{}, geom.P{}, poly.Sides())

		e.Points = make([][2]float64, 0, len(ctrls)*4)
		for _, c := range slices.Backward(ctrls) {
			s := c.Float64Slice()
			e.Points = append(e.Points, [][2]float64{s[3], s[2], s[1], s[0]}...)
		}
	}
}

func buildRects(g *graph.DGraph, r routableEdge) (rects []geom.Rect) {
	for i := 1; i < len(r.ns); i++ {
		top, btm := r.ns[i-1], r.ns[i]
		switch {

		case !top.IsVirtual && !btm.IsVirtual:
			// add one rectangle that spans from the leftmost point to the rightmost point of the two nodes
			r := geom.Rect{
				TL: geom.P{X: min(top.X, btm.X), Y: top.Y + top.H},
				BR: geom.P{X: max(top.X+top.W, btm.X+btm.W), Y: btm.Y},
			}
			rects = append(rects, r)

		case btm.IsVirtual:
			// add one rectangle that spans the entire space between the top and bottom layers
			// and one that spans the space around the virtual node
			tl := g.Layers[top.Layer]
			bl := g.Layers[btm.Layer]
			rects = append(rects, rectBetweenLayers(tl, bl))
			rects = append(rects, rectVirtualNode(btm, bl))

		case top.IsVirtual:
			tl := g.Layers[top.Layer]
			bl := g.Layers[btm.Layer]
			rects = append(rects, rectBetweenLayers(tl, bl))
		}
	}

	return
}

func rectBetweenLayers(l1, l2 *graph.Layer) geom.Rect {
	h1, h2 := l1.Head(), l2.Head()
	t1, t2 := l1.Tail(), l2.Tail()
	return geom.Rect{
		TL: geom.P{X: min(h1.X, h2.X), Y: h1.Y + max(h1.H, l1.H)},
		BR: geom.P{X: max(t1.X+t1.W, t2.X+t2.W), Y: t2.Y},
	}
}

func rectVirtualNode(vn *graph.Node, vl *graph.Layer) geom.Rect {
	switch p := vn.LayerPos; {
	case p == 0:
		// this p+1 access is safe: a layer cannot contain only one virtual node
		n := vl.Nodes[p+1]
		return geom.Rect{
			TL: geom.P{X: vn.X - 10, Y: n.Y},
			BR: geom.P{X: n.X, Y: n.Y + vl.H},
		}

	case p == vl.Len()-1:
		// this p-1 access is safe: a layer cannot contain only one virtual node
		n := vl.Nodes[p-1]
		return geom.Rect{
			TL: geom.P{X: n.X + n.W + 10, Y: n.Y},
			BR: geom.P{X: vn.X, Y: n.Y + vl.H},
		}

	default:
		n1 := vl.Nodes[p-1]
		n2 := vl.Nodes[p+1]
		// add rect between two nodes
		d := n2.X - (n1.X + n1.W)
		return geom.Rect{
			TL: geom.P{X: n1.X + n1.W + d/3, Y: n1.Y},
			BR: geom.P{X: n2.X - d/3, Y: n2.Y + vl.H},
		}
	}
}
