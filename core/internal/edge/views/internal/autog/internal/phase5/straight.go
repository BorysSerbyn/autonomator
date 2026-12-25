package phase5

import "github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"

func straight(from, to *graph.Node) [][2]float64 {
	return [][2]float64{startPoint(from), endPoint(to)}
}

// middle of lower side
func startPoint(n *graph.Node) [2]float64 {
	x := n.X + n.W/2
	y := n.Y + n.H
	return [2]float64{x, y}
}

// middle of upper side
func endPoint(to *graph.Node) [2]float64 {
	x := to.X + to.W/2
	y := to.Y
	return [2]float64{x, y}
}
