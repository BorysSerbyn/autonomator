package phase5

import "github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"

type routableEdge struct {
	*graph.Edge
	route
}

// holds information about the route an edge has to go through
type route struct {
	// nodes that the edges passes through
	// the start node is guaranteed to be the node with lesser layer, or lesser layer order
	// the end node is guaranteed to be the node with greater layer, or greater layer order
	ns []*graph.Node
}
