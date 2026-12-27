package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

func (w *writer) apply(ms ...Mutation) error {
	_, err := w.applied(ms)
	return err
}

func (w *writer) applyThenRun(ctx context.Context, ms ...Mutation) error {
	heeded, err := w.applied(ms)
	if err != nil || heeded == nil {
		return err
	}
	return heeded(ctx)
}

func (w *writer) applied(ms []Mutation) (heeded func(context.Context) error, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var nodes []statustree.Node
	var keys []string
	judge := false
	for _, m := range ms {
		var did effect
		did, err = m.apply(w.g)
		nodes, keys, judge = append(nodes, did.nodes...), append(keys, did.events...), judge || did.shown
		if err != nil {
			break
		}
	}
	for _, n := range nodes {
		if !slices.Contains(keys, n.Key()) {
			keys = append(keys, n.Key())
		}
	}
	if len(keys) == 0 && !judge {
		return nil, err
	}
	close(w.changed)
	w.changed = make(chan struct{})
	if w.says != nil {
		heeded = w.says(keys, judge)
	}
	return heeded, err
}

func (w *writer) onceWritten(says func(changed []string, shown bool) (heeded func(context.Context) error)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.says = says
}

func (w *writer) changes() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.changed
}
