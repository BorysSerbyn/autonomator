package mainloop

import (
	"cmp"
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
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

var (
	inTurn    = [...]Turn{Building, Anytime, Settling, Acting}
	onceBuilt = inTurn[1:]
)

type inSteps []map[*hookNow]bool

func (s *inSteps) add(h *hookNow) {
	for len(*s) <= h.step {
		*s = append(*s, map[*hookNow]bool{})
	}
	(*s)[h.step][h] = true
}

func (s inSteps) lowest() *hookNow {
	for _, at := range s {
		for h := range at {
			return h
		}
	}
	return nil
}

func (s inSteps) any() bool { return s.lowest() != nil }

const WaitsAtMost = time.Second

type Change struct {
	Parts      []Part
	Newcomers  []Trigger
	Evaluators []Hook
	Is         *passing.Change
}

type Part struct {
	Name  string
	ToAny bool
}

const (
	AnyPart        = ""
	JustSubscribed = "just subscribed"
)

type changed struct {
	parts     []Part
	are       map[Part]bool
	newcomers []Trigger
	awaited   awaited
}

func (c *changed) by(parts []Part) {
	if c.parts == nil {
		c.parts = parts[:len(parts):len(parts)]
		return
	}
	if c.are == nil {
		c.are = make(map[Part]bool, len(c.parts)+len(parts))
		for _, p := range c.parts {
			c.are[p] = true
		}
	}
	for _, p := range parts {
		if !c.are[p] {
			c.are[p] = true
			c.parts = append(c.parts, p)
		}
	}
}

func (l *Loop) Changed(by context.Context, c Change) { l.hasChanged(by, c, nil) }

func (l *Loop) ChangedAndFollows(by context.Context, c Change) (heeded func(ctx context.Context) error) {
	w := newWaiter(runIn(by) == nil)
	l.hasChanged(by, c, w)
	w.ends(nil)
	return w.wait
}

func (l *Loop) hasChanged(by context.Context, c Change, w *waiter) {
	builders := l.whoHears(Building, &changed{parts: c.Parts, newcomers: of(Building, c.Newcomers)})
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	who := whoAwaits(by, w, false)
	if len(c.Evaluators) > 0 {
		l.pipes.goThrough = append(l.pipes.goThrough, c.Is)
	}
	because := []*passing.Change{c.Is}
	for _, e := range c.Evaluators {
		l.arrives(&event{to: e, because: because})
	}
	l.arriveAll(builders, who)
	for _, turn := range onceBuilt {
		l.saysChanged(turn, c.Parts, of(turn, c.Newcomers), who)
	}
	who.ended(nil)
	l.mu.Unlock()
	l.goesOn()
}

func of(turn Turn, all []Trigger) (its []Trigger) {
	for _, t := range all {
		if t.Fires().Way().Turn == turn {
			its = append(its, t)
		}
	}
	return its
}

func (l *Loop) saysChanged(turn Turn, parts []Part, newcomers []Trigger, who awaited) {
	c := l.changed[turn]
	if c == nil {
		c = &changed{}
		l.changed[turn] = c
	}
	c.by(parts)
	c.newcomers = append(c.newcomers, newcomers...)
	c.awaited.byAll(who)
}

func (l *Loop) goesOn() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.firesTheNext() {
	}
	if !l.pipes.goes && l.next(Showing) != nil {
		l.pipes.goes = true
		l.Going.Go(l.worksOutThePipes)
	}
	l.holdsNoLongerThanTheLimit()
}

func (l *Loop) firesTheNext() bool {
	for _, turn := range inTurn {
		if l.changed[turn] != nil && l.isTheTurnOf(turn) {
			l.sends(turn)
			return true
		}
		if h := l.next(turn); h != nil {
			l.fires(h)
			return true
		}
	}
	return false
}

func (l *Loop) next(turn Turn) *hookNow {
	switch {
	case l.isTheTurnOf(turn):
		return cmp.Or(l.overdue[turn].lowest(), l.waiting[turn].lowest())
	case l.builds() || turn == Acting && (l.busy[Showing] > 0 || l.overdue[Showing].any()):
		return nil
	}
	return l.overdue[turn].lowest()
}

func (l *Loop) isTheTurnOf(turn Turn) bool {
	switch {
	case turn == Building || l.stops():
		return true
	case l.builds():
		return false
	case turn == Showing:
		return !l.settles()
	case turn == Acting:
		return !l.settles() && !l.shows()
	}
	return true
}

func (l *Loop) builds() bool { return l.busy[Building] > 0 || l.waiting[Building].any() }

func (l *Loop) settles() bool {
	return l.busy[Settling] > 0 || l.waiting[Settling].any() || l.changed[Settling] != nil
}

func (l *Loop) shows() bool {
	return l.busy[Showing] > 0 || l.waiting[Showing].any() || l.overdue[Showing].any()
}

func (l *Loop) sends(turn Turn) {
	c := l.changed[turn]
	l.changed[turn] = nil
	l.busy[turn]++
	l.mu.Unlock()
	each := l.whoHears(turn, c)
	l.mu.Lock()
	l.arriveAll(each, c.awaited)
	c.awaited.ended(nil)
	l.busy[turn]--
}

func (l *Loop) arriveAll(each []Hook, who awaited) {
	for _, h := range each {
		e := &event{to: h}
		e.awaited.byAll(who)
		l.arrives(e)
	}
}

func (l *Loop) whoHears(turn Turn, c *changed) (each []Hook) {
	heard := map[Hook]bool{}
	asks := func(t Trigger, part string) {
		if h := t.Fires(); !heard[h] && t.Hears(part) {
			heard[h] = true
			each = append(each, h)
		}
	}
	for _, t := range c.newcomers {
		asks(t, JustSubscribed)
	}
	for _, p := range c.parts {
		l.Hearing(turn, p.Name, func(t Trigger) { asks(t, p.Name) })
	}
	l.Hearing(turn, AnyPart, func(t Trigger) {
		for _, p := range c.parts {
			if p.ToAny {
				asks(t, p.Name)
			}
		}
	})
	return each
}

func (l *Loop) holdsNoLongerThanTheLimit() {
	switch held := l.waiting[Showing].any() || l.waiting[Acting].any() || l.changed[Acting] != nil; {
	case !held || l.builds():
		l.heldSince = time.Time{}
	case l.heldSince.IsZero():
		l.heldSince = time.Now()
	}
	if !l.heldSince.IsZero() && !l.limited {
		l.limited = true
		time.AfterFunc(time.Until(l.heldSince.Add(l.waitsAtMost())), l.lookAtTheLimit)
	}
}

func (l *Loop) waitsAtMost() time.Duration { return cmp.Or(l.WaitsAtMost, WaitsAtMost) }

func (l *Loop) lookAtTheLimit() {
	l.mu.Lock()
	l.limited = false
	if !l.heldSince.IsZero() && time.Since(l.heldSince) >= l.waitsAtMost() {
		l.heldSince = time.Time{}
		l.letsGoWhatItHolds()
	}
	l.mu.Unlock()
	l.goesOn()
}

func (l *Loop) letsGoWhatItHolds() {
	for _, h := range l.hooks {
		if h.run != nil && h.run.turn == Settling {
			l.isLate(h.run)
		}
	}
	if l.changed[Acting] != nil {
		l.sends(Acting)
	}
	for _, turn := range []Turn{Showing, Acting} {
		for h := l.waiting[turn].lowest(); h != nil; h = l.waiting[turn].lowest() {
			h.waits[0].overdue = true
			l.waitsForItsTurn(h)
		}
	}
}

func (l *Loop) isLate(r *run) {
	if !r.late {
		r.late = true
		l.busy[r.turn]--
	}
}

func (l *Loop) OnceBuilt(ctx context.Context) error {
	for {
		l.mu.Lock()
		if !l.builds() {
			l.mu.Unlock()
			return nil
		}
		if l.built == nil {
			l.built = make(chan struct{})
		}
		built := l.built
		l.mu.Unlock()
		select {
		case <-built:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (l *Loop) StillBuilds() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.builds()
}

func (l *Loop) saysWhenBuilt() {
	if l.built != nil && !l.builds() {
		close(l.built)
		l.built = nil
	}
}
