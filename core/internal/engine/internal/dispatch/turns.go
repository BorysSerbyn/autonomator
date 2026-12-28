package dispatch

import (
	"context"
	"slices"
	"time"
)

type Turn int

const (
	Anytime Turn = iota
	Building
	Settling
	Showing
	Acting
)

type position struct {
	turn Turn
	step int
}

func (w Way) position() position { return position{w.Turn, w.Step} }

func (p position) before(q position) bool {
	return p.turn < q.turn || p.turn == q.turn && p.step < q.step
}

var building = position{turn: Building}

func (d *Dispatcher) goes(at position, more int) {
	if d.going == nil {
		d.going = map[position]int{}
	}
	if d.going[at] += more; d.going[at] == 0 {
		delete(d.going, at)
	}
}

const (
	WaitsAtMost = time.Second
	HangsAfter  = time.Minute
)

func (d *Dispatcher) hasToWait(at position) bool {
	if d.closing || at.turn <= Settling {
		return false
	}
	for earlier := range d.going {
		if earlier.before(at) {
			return true
		}
	}
	return slices.ContainsFunc(d.held, func(h *Job) bool { return h.way.position().before(at) })
}

func (d *Dispatcher) HasToWait(w Way) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hasToWait(w.position())
}

func (d *Dispatcher) heldOf(hook string) int {
	return slices.IndexFunc(d.held, func(h *Job) bool { return h.Hook() == hook })
}

func (d *Dispatcher) hold(j *Job) {
	if i := d.heldOf(j.Hook()); i >= 0 {
		d.held[i].absorb(j)
		return
	}
	d.held = append(d.held, j)
	if d.limit == nil {
		d.waitsFromNow()
	}
}

func (d *Dispatcher) waitedEnough(round int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.limit == nil || d.round != round {
		return
	}
	for _, t := range d.targets {
		if t.busy && t.running.way.awaited() && t.running.way.Turn != Building && !t.late {
			t.late = true
			d.goes(t.running.way.position(), -1)
		}
	}
	d.letGoWhatCan()
	if len(d.held) > 0 {
		d.waitsFromNow()
	}
}

func (d *Dispatcher) waitsFromNow() {
	d.round++
	round := d.round
	d.limit = time.AfterFunc(d.waitsAtMost(), func() { d.waitedEnough(round) })
}

func (d *Dispatcher) nextHeld() position {
	next := d.held[0].way.position()
	for _, j := range d.held {
		if at := j.way.position(); at.before(next) {
			next = at
		}
	}
	return next
}

func (d *Dispatcher) letGo(goes func(position) bool) {
	for len(d.held) > 0 {
		next := d.nextHeld()
		if !goes(next) {
			break
		}
		held := d.held
		d.held = nil
		for _, j := range held {
			if j.way.position() == next {
				d.place(j)
			} else {
				d.held = append(d.held, j)
			}
		}
	}
	if len(d.held) == 0 && d.limit != nil {
		d.limit.Stop()
		d.limit = nil
	}
}

func (d *Dispatcher) letGoWhatCan() {
	if len(d.held) > 0 {
		d.letGo(func(at position) bool { return !d.hasToWait(at) })
	}
}

func (d *Dispatcher) waitsAtMost() time.Duration {
	if d.WaitsAtMost > 0 {
		return d.WaitsAtMost
	}
	return WaitsAtMost
}

func (t *target) began(d *Dispatcher, j *Job) {
	t.busy, t.running, t.late, t.hangs = true, j, false, false
	if j.way.awaited() {
		d.goes(j.way.position(), 1)
	}
}

func (t *target) ended(d *Dispatcher) {
	if t.busy && t.running.way.awaited() && !t.late {
		d.goes(t.running.way.position(), -1)
	}
	t.busy, t.running, t.late, t.hangs = false, nil, false, false
}

func (d *Dispatcher) watchedForHanging(j *Job, run func() error) func() error {
	says := func(bool) {}
	if d.Hangs != nil && (j.way.Turn == Building || j.way.Turn == Settling) {
		says = func(does bool) { d.Hangs(j.Hook(), does) }
	}
	return func() error {
		told := make(chan struct{})
		watch := time.AfterFunc(d.hangsAfter(), func() { d.goesOnWithout(j); says(true); close(told) })
		err := run()
		if !watch.Stop() {
			<-told
			says(false)
		}
		return err
	}
}

func (d *Dispatcher) hangsAfter() time.Duration {
	if d.HangsAfter > 0 {
		return d.HangsAfter
	}
	return HangsAfter
}

func (d *Dispatcher) goesOnWithout(j *Job) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[j.Hook()]
	t.hangs = true
	for _, waits := range append(t.waits(), j) {
		waits.letsGo()
	}
	if j.way.awaited() && !t.late {
		t.late = true
		d.goes(j.way.position(), -1)
	}
	d.letGoWhatCan()
	d.saysWhenBuilt()
}

func (d *Dispatcher) OnceBuilt(ctx context.Context) error {
	for {
		d.mu.Lock()
		if d.going[building] == 0 {
			d.mu.Unlock()
			return nil
		}
		if d.built == nil {
			d.built = make(chan struct{})
		}
		built := d.built
		d.mu.Unlock()
		select {
		case <-built:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (d *Dispatcher) StillBuilds() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.going[building] > 0
}

func (d *Dispatcher) saysWhenBuilt() {
	if d.going[building] == 0 && d.built != nil {
		close(d.built)
		d.built = nil
	}
}
