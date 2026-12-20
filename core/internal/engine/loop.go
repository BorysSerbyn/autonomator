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
	change, after, err := l.applying(ms)
	if change > 0 {
		l.save(change)
	}
	return after, err
}

func (l *loop) save(change int) {
	l.saving.Lock()
	defer l.saving.Unlock()
	l.mu.Lock()
	if l.saved >= change {
		l.mu.Unlock()
		return
	}
	upTo := l.changes
	b, err := l.g.toSave()
	l.mu.Unlock()
	if err == nil {
		err = l.g.write(b)
	}
	l.g.stateFile().wrote(err)
	l.mu.Lock()
	l.saved = upTo
	l.mu.Unlock()
}

func (l *loop) applying(ms []Mutation) (change int, after func() (ran func(context.Context) error), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	g := l.g
	same, bookkeeping, took := true, true, false
	var changed []string
	for _, m := range ms {
		r, reads := m.(reading)
		unchanged := reads && r.unchanged(g)
		if err = m.apply(g); err != nil {
			break
		}
		took = true
		if nc, ok := m.(nodesChange); ok && !unchanged {
			for _, n := range nc.changed(g) {
				if !slices.Contains(changed, n.Key()) {
					changed = append(changed, n.Key())
				}
			}
		}
		rec, isRecord := m.(record)
		same = same && unchanged
		bookkeeping = bookkeeping && isRecord && rec.bookkeeping()
	}
	if !took {
		return 0, nil, err
	}
	if !same {
		l.changes++
		change = l.changes
	}
	if l.afterChange == nil {
		return change, nil, err
	}
	judge := !same && !bookkeeping
	return change, func() func(context.Context) error { return l.afterChange(changed, judge) }, err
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
