package phase1

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"
)

// Process runs this cycle breaking algorithm on the input graph. The graph must be connected.
func Process(g *graph.DGraph, params graph.Params) {

	// self-loop edges are removed from the edge list in a preprocessing step
	// if that changes, reevaluate whether short-circuiting still makes sense here
	if len(g.Nodes) == 1 {
		return
	}

	// preprocessing
	removeTwoNodeCycles(g)
	if !hasCycles(g) {
		return
	}
	execGreedy(g, params)

	if hasCycles(g) {
		panic("cyclebreaking: graph is still cyclic")
	}
}

func removeTwoNodeCycles(g *graph.DGraph) {
	type pair [2]*graph.Node

	seen := map[pair]bool{}
	rev := graph.EdgeSet{}

	for _, e := range g.Edges {
		a, b := e.From, e.To
		if seen[pair{b, a}] {
			rev[e] = true
		} else {
			seen[pair{a, b}] = true
		}
	}
	for e := range rev {
		e.Reverse()
	}
}
