package autog

import "github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"

type options struct {
	params graph.Params
	output output
}

type output struct {
	includeVirtual bool
}

var defaultOptions = options{
	params: graph.Params{
		GreedyCycleBreakerRandomNodeChoice:       false,
		NetworkSimplexThoroughness:               28,
		NetworkSimplexMaxIterFactor:              0,
		NetworkSimplexBalance:                    graph.OptionNsBalanceV,
		VirtualNodeFixedSize:                     0.0,
		WMedianMaxIter:                           24,
		NetworkSimplexAuxiliaryGraphWeightFactor: 4,
		LayerSpacing:                             150.0,
		NodeSpacing:                              60.0,
		BrandesKoepfLayout:                       -1,
		// without a fixed default size, spline routing may fail.
		// the layer height is computed at the end of phase 4 based on the nodes height;
		// if the node size wasn't set and remains zero, the layer height is also zero
		// and that breaks the shortest path router
		NodeFixedH: 50.0,
		NodeFixedW: 50.0,
	},
	output: defaultOutputOptions,
}

var defaultOutputOptions = output{
	includeVirtual: false,
}

type Option func(*options)
