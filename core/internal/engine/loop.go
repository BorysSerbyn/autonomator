package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

func (l *loop) submit(flow *Flow, c Changes) error {
	if err := flow.allows(c); err != nil {
		return err
	}
	return l.take(c)
}

func (l *loop) take(c Changes) error {
	ms := c.Mutations
	var lines []string
	for _, n := range c.Notifications {
		if n.Log {
			lines = append(lines, n.Title)
			continue
		}
		ms = append(ms, n)
	}
	err := l.apply(ms...)
	for _, line := range lines {
		logf("%s", line)
	}
	return err
}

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
	judge := false
	for _, m := range ms {
		var did effect
		did, err = m.apply(l.g)
		nodes, judge = append(nodes, did.nodes...), judge || did.shown
		if err != nil {
			break
		}
	}
	var keys []string
	for _, n := range nodes {
		if !slices.Contains(keys, n.Key()) {
			keys = append(keys, n.Key())
		}
	}
	if slices.ContainsFunc(nodes, l.g.exists.AnswersAnew) {
		keys = append(keys, answers)
	}
	if len(keys) == 0 && !judge {
		return nil, err
	}
	close(l.changed)
	l.changed = make(chan struct{})
	if l.afterChange == nil {
		return nil, err
	}
	return func() func(context.Context) error { return l.afterChange(keys, judge) }, err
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
