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

type goesFirst struct {
	now         time.Time
	all, waited position
}

func (d *Dispatcher) goesFirst() goesFirst {
	last := position{turn: Acting + 1}
	is := goesFirst{time.Now(), last, last}
	for at := range d.going {
		if at.before(is.all) {
			is.all = at
		}
		if at.before(is.waited) && at.turn != Settling {
			is.waited = at
		}
	}
	for _, j := range d.held {
		at := j.way.position()
		if at.before(is.all) {
			is.all = at
		}
		if at.before(is.waited) && j.waitedEnough(is.now) {
			is.waited = at
		}
	}
	return is
}

func (f goesFirst) goesBefore(j *Job) bool {
	at := j.way.position()
	return f.all.before(at) && (f.waited.before(at) || !j.waitedEnough(f.now))
}

func (d *Dispatcher) hasToWait(j *Job) bool {
	return !d.closing && j.way.Turn > Settling && d.goesFirst().goesBefore(j)
}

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

func (d *Dispatcher) heldOf(hook string) int {
	return slices.IndexFunc(d.held, func(h *Job) bool { return h.Hook() == hook })
}

func (d *Dispatcher) hold(j *Job) {
	now := time.Now()
	j.waitsNoLongerThan(now.Add(d.waitsAtMost()))
	if i := d.heldOf(j.Hook()); i >= 0 {
		d.held[i].absorb(j)
	} else {
		d.held = append(d.held, j)
	}
	until := j.waitsUntil
	if j.waitedEnough(now) {
		until = now.Add(d.waitsAtMost())
	}
	d.looksAgainAt(until)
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
	now := time.Now()
	for _, j := range d.held {
		j.waitsNoLongerThan(now)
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
		d.held = slices.DeleteFunc(d.held, func(j *Job) bool {
			if !d.closing && first.goesBefore(j) {
				return false
			}
			goes = append(goes, j)
			return true
		})
		if len(goes) == 0 {
			return
		}
		for _, j := range goes {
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
	t.busy, t.running, t.late, t.hangs, t.stuck = true, j, false, false, false
	if j.way.awaited() {
		d.goes(j.way.position(), 1)
	}
}

func (t *target) ended(d *Dispatcher) {
	if t.busy && t.running.way.awaited() && !t.late {
		d.goes(t.running.way.position(), -1)
	}
	t.busy, t.running, t.late, t.hangs, t.stuck = false, nil, false, false, false
}

func ifItTakes(longerThan time.Duration, then func(), run func() error) (tookLonger bool, err error) {
	done := make(chan struct{})
	watch := time.AfterFunc(longerThan, func() { then(); close(done) })
	err = run()
	if watch.Stop() {
		return false, err
	}
	<-done
	return true, err
}

func (d *Dispatcher) watchedForHanging(j *Job, run func() error) func() error {
	return func() error {
		_, err := ifItTakes(d.hangsAfter(), func() { d.goesOnWithout(j) }, run)
		return err
	}
}

func (d *Dispatcher) watchedForBeingStuck(hook string, atMost time.Duration, run func() error) error {
	if atMost == 0 {
		return run()
	}
	wasStuck, err := ifItTakes(atMost, func() {
		d.Stuck(hook, true)
		d.nobodyWaitsFor(hook)
	}, run)
	if wasStuck {
		d.Stuck(hook, false)
	}
	return err
}

func (d *Dispatcher) nobodyWaitsFor(hook string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[hook]
	t.stuck = true
	t.letsGoOfAll()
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
	t.letsGoOfAll()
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
