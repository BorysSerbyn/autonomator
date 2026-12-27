package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

func (l *loop) apply(ms ...Mutation) error {
	after, err := l.applied(ms)
	if after != nil {
		after()
	}
	return err
}

func (l *loop) applyThenRun(ctx context.Context, ms ...Mutation) error {
	after, err := l.applied(ms)
	if after != nil {
		if ran := after(); err == nil && ran != nil {
			err = ran(ctx)
		}
	}
	return err
}

func (l *loop) applied(ms []Mutation) (after func() (ran func(context.Context) error), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var nodes []statustree.Node
	var keys []string
	judge := false
	for _, m := range ms {
		var did effect
		did, err = m.apply(l.g)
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
	close(l.changed)
	l.changed = make(chan struct{})
	var heeded func(context.Context) error
	if l.says != nil {
		heeded = l.says(keys, judge)
	}
	if l.afterChange == nil {
		return func() func(context.Context) error { return heeded }, err
	}
	return func() func(context.Context) error {
		if ran := l.afterChange(keys, judge); heeded == nil {
			return ran
		}
		return heeded
	}, err
}

func (l *loop) onceWritten(says func(changed []string, shown bool) (heeded func(context.Context) error)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.says = says
}

func (l *loop) changes() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.changed
}

func (l *loop) onEachChange(after func(changed []string, judge bool) (ran func(context.Context) error), running func(ctx context.Context, dues []dispatch.Due) error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.afterChange, l.running = after, running
}
