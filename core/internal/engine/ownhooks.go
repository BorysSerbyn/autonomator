package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type hookOwner interface {
	statustree.Node
	ownHooks() []*Hook
}

func changesTo(key string) string { return "changes to " + key }

func deliveryTo(owner hookOwner) Delivery {
	if d, ok := owner.(delivering); ok {
		return d.delivery()
	}
	return Delivery{Staleness: dispatch.NeverStale, Batch: true, Newest: true}
}
