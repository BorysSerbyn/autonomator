package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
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
	var keys []string
	judge := false
	for _, m := range ms {
		var did effect
		did, err = m.apply(l.g)
		for _, n := range did.nodes {
			if !slices.Contains(keys, n.Key()) {
				keys = append(keys, n.Key())
			}
		}
		judge = judge || did.shown
		if err != nil {
			break
		}
	}
	if len(keys) == 0 && !judge || l.afterChange == nil {
		return nil, err
	}
	return func() func(context.Context) error { return l.afterChange(keys, judge) }, err
}

func (l *loop) changed(ctx context.Context) error {
	l.mu.Lock()
	told := l.told
	l.mu.Unlock()
	if told == nil {
		return nil
	}
	return told(ctx)
}

func (l *loop) onEachChange(after func(changed []string, judge bool) (ran func(context.Context) error), told func(ctx context.Context) error, acting func(ctx context.Context, x any, log io.Writer) (any, error)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.afterChange, l.told, l.acting = after, told, acting
}

func (l *loop) answer(ctx context.Context, x any, log io.Writer) (any, error) {
	switch x := x.(type) {
	case Mutation:
		return x, l.applyThenRun(ctx, x)
	case question:
		return x.answer(ctx, l.g)
	}
	l.mu.Lock()
	acting := l.acting
	l.mu.Unlock()
	if acting == nil {
		return nil, fmt.Errorf("only the daemon does %s", kindOf(x))
	}
	return acting(ctx, x, log)
}
