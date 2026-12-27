package dispatch

import (
	"context"
	"slices"
	"time"
)

type Turn int

const (
	Anytime Turn = iota
	Settling
	Showing
	Acting
	turns
)

const (
	WaitsAtMost = time.Second
	HangsAfter  = time.Minute
)

func (d *Dispatcher) hasToWait(turn Turn) bool {
	if d.closing {
		return false
	}
	for earlier := Settling; earlier < turn; earlier++ {
		if d.going[earlier] > 0 || slices.ContainsFunc(d.held, func(h *Due) bool { return h.Turn == earlier }) {
			return true
		}
	}
	return false
}

func (d *Dispatcher) hold(ctx context.Context, due *Due) {
	if i := slices.IndexFunc(d.held, func(h *Due) bool { return h.Hook() == due.Hook() }); i >= 0 {
		d.held[i].absorb(due)
		return
	}
	d.held = append(d.held, due)
	if d.limit == nil {
		d.round++
		round := d.round
		d.limit = time.AfterFunc(d.waitsAtMost(), func() { d.waitedEnough(ctx, round) })
	}
}

func (d *Dispatcher) waitedEnough(ctx context.Context, round int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.limit == nil || d.round != round {
		return
	}
	for _, t := range d.targets {
		if t.busy && t.turn != Anytime && !t.late {
			t.late = true
			d.going[t.turn]--
		}
	}
	d.letGo(ctx, func(Turn) bool { return true })
}

func (d *Dispatcher) letGo(ctx context.Context, goes func(Turn) bool) {
	for turn := Showing; turn < turns; turn++ {
		if !goes(turn) {
			break
		}
		held := d.held
		d.held = nil
		for _, due := range held {
			if due.Turn == turn {
				d.place(ctx, due)
			} else {
				d.held = append(d.held, due)
			}
		}
	}
	if len(d.held) == 0 && d.limit != nil {
		d.limit.Stop()
		d.limit = nil
	}
}

func (d *Dispatcher) letGoWhatCan(ctx context.Context) {
	if len(d.held) > 0 {
		d.letGo(ctx, func(turn Turn) bool { return !d.hasToWait(turn) })
	}
}

func (d *Dispatcher) waitsAtMost() time.Duration {
	if d.WaitsAtMost > 0 {
		return d.WaitsAtMost
	}
	return WaitsAtMost
}

func (t *target) began(d *Dispatcher, due *Due) {
	t.busy, t.running, t.turn, t.late = true, due, due.Turn, false
	if turn := due.Turn; turn != Anytime {
		d.going[turn]++
	}
}

func (t *target) ended(d *Dispatcher) {
	if t.busy && t.turn != Anytime && !t.late {
		d.going[t.turn]--
	}
	t.busy, t.running, t.late = false, nil, false
}

func (d *Dispatcher) watchedForHanging(due *Due, run func() error) error {
	if d.Hangs == nil || due.Turn != Settling {
		return run()
	}
	after := d.HangsAfter
	if after == 0 {
		after = HangsAfter
	}
	told := make(chan struct{})
	watch := time.AfterFunc(after, func() { d.Hangs(due.Hook(), true); close(told) })
	err := run()
	if !watch.Stop() {
		<-told
		d.Hangs(due.Hook(), false)
	}
	return err
}

func (d *Dispatcher) OnceIdle(ctx context.Context, hook string) error {
	for {
		d.mu.Lock()
		t := d.targets[hook]
		if t == nil || !t.busy && len(t.pending) == 0 {
			d.mu.Unlock()
			return nil
		}
		if t.idle == nil {
			t.idle = make(chan struct{})
		}
		idle := t.idle
		d.mu.Unlock()
		select {
		case <-idle:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
