package phase3

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"
)

// Process runs this ordering algorithm on the input graph. The graph nodes must be layered.
func Process(g *graph.DGraph, params graph.Params) {

	if len(g.Nodes) == 1 {
		// a single node defaults to position zero in layer zero
		return
	}

	execWeightedMedian(g, params)
}
