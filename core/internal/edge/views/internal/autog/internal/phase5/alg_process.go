package phase5

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"
)

func Process(g *graph.DGraph) {

	// currently self-loops are ignored, but it might make sense to route them here instead
	// in that case, this code would have to account for graphs with a single node and a self-loop, e.g. N1 -> N1
	// instead of short-circuit
	if len(g.Nodes) == 1 {
		return
	}

	// side effects: this call merges long edges, basically undoes phase 3's breakLongEdges.
	// virtual nodes which the edges go through are collected into route structs
	// after this call, graph traversals that follow directed edges won't see virtual nodes anymore
	routableEdges := mergeLongEdges(g)

	execPolylineRouting(g, routableEdges)
}
