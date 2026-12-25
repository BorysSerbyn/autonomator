package preprocessor

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/processor"
)

func IgnoreSelfLoops(g *graph.DGraph) processor.F {
	del := graph.EdgeSet{}
	for _, e := range g.Edges {
		if e.From == e.To {
			del[e] = true
		}
	}
	for e := range del {
		// using the appropriate From-Out and To-In fields for clarity,
		// but it's always the same node with the same incoming and outgoing edge
		e.From.Out.Remove(e)
		e.To.In.Remove(e)
		g.Edges.Remove(e)
	}
	return func(g *graph.DGraph) {
		for e := range del {
			e.From.Out.Add(e)
			e.To.In.Add(e)
			g.Edges.Add(e)
		}
	}
}
