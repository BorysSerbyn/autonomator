package dispatch

import (
	"context"
	"maps"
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

const WaitsAtMost = time.Second

type goesFirst struct{ all, waited position }

func (d *Dispatcher) goesFirst() goesFirst {
	last := position{turn: Acting + 1}
	is := goesFirst{last, last}
	for at := range d.going {
		if at.before(is.all) {
			is.all = at
		}
		if at.before(is.waited) && at.turn != Settling {
			is.waited = at
		}
	}
	for at := range d.held {
		if at.before(is.all) {
			is.all = at.position
		}
		if at.waitedEnough && at.before(is.waited) {
			is.waited = at.position
		}
	}
	return is
}

func (f goesFirst) goesBefore(at place) bool {
	return f.all.before(at.position) && (!at.waitedEnough || f.waited.before(at.position))
}

func (d *Dispatcher) hasToWait(j *Job) bool {
	return !d.closing && j.way.Turn > Settling && d.goesFirst().goesBefore(j.placeAt(time.Now()))
}

type place struct {
	position
	waitedEnough bool
}

func (j *Job) placeAt(now time.Time) place { return place{j.way.position(), j.waitedEnough(now)} }

func (j *Job) waitedEnough(now time.Time) bool {
	return !j.waitsUntil.IsZero() && !now.Before(j.waitsUntil)
}

func (j *Job) waitsNoLongerThan(until time.Time) {
	if j.waitsUntil.IsZero() || !until.IsZero() && until.Before(j.waitsUntil) {
		j.waitsUntil = until
	}
}

func (d *Dispatcher) HasToWaitAfterAll(ctx context.Context) bool {
	j, inAJob := ctx.Value(jobKey{}).(*Job)
	if !inAJob {
		return false
	}
	d.mu.Lock()
	waits, again := d.hasToWait(j), Job{Why: j.Why, waitsUntil: j.waitsUntil}
	if waits {
		again = again.CausedBy(causesIn(j.followers())...)
	}
	d.mu.Unlock()
	if waits {
		d.Take(again)
	}
	return waits
}

func (d *Dispatcher) SetOff(by context.Context, jobs ...Job) {
	if j, inAJob := by.Value(jobKey{}).(*Job); inAJob {
		d.mu.Lock()
		for i := range jobs {
			jobs[i].waitsNoLongerThan(j.waitsUntil)
		}
		d.mu.Unlock()
	}
	d.Take(jobs...)
}

func (d *Dispatcher) hold(j *Job) {
	now := time.Now()
	t := d.target(j.Hook())
	if was := d.letsGo(t); was != nil {
		was.absorb(j)
		j = was
	}
	j.waitsNoLongerThan(now.Add(d.waitsAtMost()))
	t.held = j
	d.holdsAt(j.placeAt(now), j)
	if until := j.waitsUntil; until.After(now) {
		d.looksAgainAt(until)
	} else {
		d.looksAgainAt(now.Add(d.waitsAtMost()))
	}
}

func (d *Dispatcher) holdsAt(at place, j *Job) {
	if d.held == nil {
		d.held = map[place]map[*Job]bool{}
	}
	if d.held[at] == nil {
		d.held[at] = map[*Job]bool{}
	}
	d.held[at][j], j.heldAt = true, at
}

func (d *Dispatcher) letsGo(t *target) (was *Job) {
	if was = t.held; was != nil {
		t.held = nil
		if delete(d.held[was.heldAt], was); len(d.held[was.heldAt]) == 0 {
			delete(d.held, was.heldAt)
		}
	}
	return was
}

func (d *Dispatcher) looksAgainAt(at time.Time) {
	if d.limit != nil && !at.Before(d.limitAt) {
		return
	}
	d.stopsLooking()
	d.round++
	round := d.round
	d.limitAt, d.limit = at, time.AfterFunc(time.Until(at), func() { d.waitedEnough(round) })
}

func (d *Dispatcher) stopsLooking() {
	if d.limit != nil {
		d.limit.Stop()
		d.limit = nil
	}
}

func (d *Dispatcher) waitedEnough(round int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.limit == nil || d.round != round {
		return
	}
	d.limit = nil
	for _, t := range d.targets {
		if t.busy && t.running.way.awaited() && t.running.way.Turn != Building && !t.late {
			t.late = true
			d.goes(t.running.way.position(), -1)
		}
	}
	now, held := time.Now(), d.held
	d.held = nil
	for _, jobs := range held {
		for j := range jobs {
			j.waitsNoLongerThan(now)
			d.holdsAt(j.placeAt(now), j)
		}
	}
	d.letGoWhatCan()
	if len(d.held) > 0 {
		d.looksAgainAt(now.Add(d.waitsAtMost()))
	}
}

func (d *Dispatcher) letGoWhatCan() {
	for len(d.held) > 0 {
		var goes []*Job
		first := d.goesFirst()
		for at, jobs := range d.held {
			if d.closing || !first.goesBefore(at) {
				goes = slices.AppendSeq(goes, maps.Keys(jobs))
			}
		}
		if len(goes) == 0 {
			return
		}
		for _, j := range goes {
			d.letsGo(d.target(j.Hook()))
			d.place(j)
		}
	}
	d.stopsLooking()
}

func (d *Dispatcher) waitsAtMost() time.Duration {
	if d.WaitsAtMost > 0 {
		return d.WaitsAtMost
	}
	return WaitsAtMost
}

func (t *target) began(d *Dispatcher, j *Job) {
	t.busy, t.running, t.late, t.stuck = true, j, false, false
	if j.way.awaited() {
		d.goes(j.way.position(), 1)
	}
}

func (t *target) ended(d *Dispatcher) {
	if t.busy && t.running.way.awaited() && !t.late {
		d.goes(t.running.way.position(), -1)
	}
	if t.countdown != nil {
		t.countdown.Stop()
	}
	t.busy, t.running, t.late, t.stuck, t.countdown = false, nil, false, false, nil
}

const sleepCountsFor = time.Second

func (d *Dispatcher) getsStuckAfter(atMost time.Duration, hook string, j *Job) {
	if atMost == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.countsDown(atMost, hook, j)
}

func (d *Dispatcher) countsDown(left time.Duration, hook string, j *Job) {
	step := min(left, sleepCountsFor)
	d.targets[hook].countdown = time.AfterFunc(step, func() {
		if d.runsOut(left-step, hook, j) {
			d.stuckOrNot(hook)
		}
	})
}

func (d *Dispatcher) runsOut(left time.Duration, hook string, j *Job) (stuck bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[hook]
	switch {
	case t == nil || t.running != j:
		return false
	case left > 0:
		d.countsDown(left, hook, j)
		return false
	}
	t.stuck = true
	for _, waits := range append(t.waits(), j) {
		t.letsGoOf(waits)
	}
	if j.way.awaited() && !t.late {
		t.late = true
		d.goes(j.way.position(), -1)
	}
	d.letGoWhatCan()
	d.saysWhenBuilt()
	return true
}

func (d *Dispatcher) stuckOrNot(hook string) {
	if d.StuckOrNot != nil {
		d.StuckOrNot(hook)
	}
}

func (d *Dispatcher) IsStuck(hook string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[hook]
	return t != nil && t.stuck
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
