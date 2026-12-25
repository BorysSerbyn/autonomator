package phase4

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"
)

// Process runs this positioning algorithm on the input graph. The graph nodes must be layered and ordered.
func Process(g *graph.DGraph, params graph.Params) {

	if len(g.Nodes) == 1 {
		// the node defaults to position (0,0) and the layer is as large as the node itself
		g.Layers[0].W = g.Nodes[0].W
		g.Layers[0].H = g.Nodes[0].H
		return
	}

	execBrandesKoepf(g, params)
	assignYCoords(g, params.LayerSpacing)
}

func assignYCoords(g *graph.DGraph, layerSpacing float64) {
	y := 0.0
	for _, l := range g.Layers {
		for _, n := range l.Nodes {
			n.Y = y
		}
		y += l.H + layerSpacing
	}
}
