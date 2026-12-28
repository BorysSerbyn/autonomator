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
	if turn <= Settling {
		return false
	}
	for earlier := Building; earlier < turn; earlier++ {
		if d.going[earlier] > 0 || slices.ContainsFunc(d.held, func(h *Job) bool { return h.way.Turn == earlier }) {
			return true
		}
	}
	return false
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
			d.going[t.running.way.Turn]--
		}
	}
	d.letGo(func(Turn) bool { return d.going[Building] == 0 })
	if len(d.held) > 0 {
		d.waitsFromNow()
	}
}

func (d *Dispatcher) waitsFromNow() {
	d.round++
	round := d.round
	d.limit = time.AfterFunc(d.waitsAtMost(), func() { d.waitedEnough(round) })
}

func (d *Dispatcher) letGo(goes func(Turn) bool) {
	for turn := Showing; turn < turns; turn++ {
		if !goes(turn) {
			break
		}
		held := d.held
		d.held = nil
		for _, j := range held {
			if j.way.Turn == turn {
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
		d.letGo(func(turn Turn) bool { return !d.hasToWait(turn) })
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
		d.going[j.way.Turn]++
	}
}

func (t *target) ended(d *Dispatcher) {
	if t.busy && t.running.way.awaited() && !t.late {
		d.going[t.running.way.Turn]--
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
		d.going[j.way.Turn]--
	}
	d.letGoWhatCan()
	d.saysWhenBuilt()
}

func (d *Dispatcher) OnceBuilt(ctx context.Context) error {
	for {
		d.mu.Lock()
		if d.going[Building] == 0 {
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
	return d.going[Building] > 0
}

func (d *Dispatcher) saysWhenBuilt() {
	if d.going[Building] == 0 && d.built != nil {
		close(d.built)
		d.built = nil
	}
}
