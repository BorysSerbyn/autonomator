package phase2

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/graph"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views/internal/autog/internal/ns"
)

func execNetworkSimplex(g *graph.DGraph, params graph.Params) {
	new(ns.Processor).Exec(g, params)
}
