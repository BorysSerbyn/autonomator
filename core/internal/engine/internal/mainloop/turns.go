package mainloop

import (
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

const WaitsAtMost = time.Second

func (l *Loop) waitsAtMost() time.Duration {
	if l.WaitsAtMost > 0 {
		return l.WaitsAtMost
	}
	return WaitsAtMost
}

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
	until     time.Time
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
	until := time.Now().Add(l.waitsAtMost())
	builders := l.whoHears(Building, &changed{parts: c.Parts, newcomers: of(Building, c.Newcomers)})
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	var who awaited
	if r := runIn(by); r != nil {
		who.byWhoFollows(r.awaited)
	}
	if w != nil {
		who.by(w, false)
	}
	set := &setOff{is: c.Is}
	for _, e := range c.Evaluators {
		l.pipes.hear(e, until, false, set)
	}
	l.arriveAll(builders, until, who)
	for _, turn := range onceBuilt {
		l.saysChanged(turn, c.Parts, of(turn, c.Newcomers), until, who)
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

func (l *Loop) saysChanged(turn Turn, parts []Part, newcomers []Trigger, until time.Time, who awaited) {
	c := l.changed[turn]
	if c == nil {
		c = &changed{until: until}
		l.changed[turn] = c
	}
	c.by(parts)
	c.newcomers = append(c.newcomers, newcomers...)
	c.awaited.byAll(who)
}

func (l *Loop) goesOn() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.next() {
	}
	l.looksAgain()
}

func (l *Loop) next() bool {
	now := time.Now()
	l.pipes.age(now)
	for _, turn := range inTurn {
		if c := l.changed[turn]; c != nil && l.mayGo(turn, c.until, now) {
			l.changed[turn] = nil
			l.sends(turn, c)
			return true
		}
		for h := range l.waiting[turn] {
			if l.mayGo(turn, h.waits[0].until, now) {
				l.fires(turn, h)
				return true
			}
			if turn != Acting {
				break
			}
		}
	}
	if !l.pipes.goes && l.nextPipe() != nil {
		l.pipes.goes = true
		l.Going.Go(l.worksOutThePipes)
	}
	return false
}

func (l *Loop) builds() bool { return l.busy[Building] > 0 || len(l.waiting[Building]) > 0 }

func (l *Loop) settles() bool { return l.busy[Settling] > 0 || len(l.waiting[Settling]) > 0 }

func (l *Loop) mayGo(turn Turn, until, now time.Time) bool {
	switch {
	case turn == Building || l.stops():
		return true
	case l.builds():
		return false
	case turn != Acting || !l.settles() && l.pipes.none():
		return true
	}
	return !now.Before(until) && !l.pipes.anyWaitedEnough()
}

func (l *Loop) sends(turn Turn, c *changed) {
	l.busy[turn]++
	l.mu.Unlock()
	each := l.whoHears(turn, c)
	l.mu.Lock()
	l.arriveAll(each, c.until, c.awaited)
	c.awaited.ended(nil)
	l.busy[turn]--
}

func (l *Loop) arriveAll(each []*event, until time.Time, who awaited) {
	for _, e := range each {
		e.until = until
		e.awaited.byAll(who)
		l.arrives(e)
	}
}

type hearers struct {
	each []*event
	of   map[Hook]*event
}

func (l *Loop) whoHears(turn Turn, c *changed) []*event {
	var hs hearers
	for _, t := range c.newcomers {
		hs.asks(l, t, JustSubscribed)
	}
	for _, p := range c.parts {
		l.Hearing(turn, p.Name, func(t Trigger) { hs.asks(l, t, p.Name) })
	}
	l.Hearing(turn, AnyPart, func(t Trigger) {
		for _, p := range c.parts {
			if p.ToAny {
				hs.asks(l, t, p.Name)
			}
		}
	})
	return hs.each
}

func (hs *hearers) asks(l *Loop, t Trigger, part string) {
	h := t.Fires()
	e := hs.of[h]
	switch {
	case e != nil && e.wanted:
		return
	case e == nil && !l.Busy(h.Name()):
		if !t.Hears(part) {
			return
		}
		e = &event{to: h, wanted: true}
	case e == nil:
		e = &event{to: h}
		fallthrough
	default:
		e.asks = append(e.asks, ask{t, part})
	}
	if hs.of[h] == nil {
		if hs.of == nil {
			hs.of = map[Hook]*event{}
		}
		hs.of[h] = e
		hs.each = append(hs.each, e)
	}
}

func (l *Loop) heldUntil() time.Time {
	at := l.pipes.earliest
	if c := l.changed[Acting]; c != nil {
		at = earliest(at, c.until)
	}
	for h := range l.waiting[Acting] {
		at = earliest(at, h.waits[0].until)
	}
	return at
}

func (l *Loop) looksAgain() {
	if l.looks || l.builds() {
		return
	}
	if left := time.Until(l.heldUntil()); left > 0 {
		l.looks = true
		time.AfterFunc(left, l.waitedEnough)
	}
}

func earliest(a, b time.Time) time.Time {
	if a.IsZero() || b.Before(a) && !b.IsZero() {
		return b
	}
	return a
}

func (l *Loop) waitedEnough() {
	l.mu.Lock()
	l.looks = false
	if until := l.heldUntil(); !until.IsZero() && !time.Now().Before(until) {
		for _, h := range l.hooks {
			if r := h.run; r != nil && r.turn == Settling {
				l.isLate(r)
			}
		}
	}
	l.mu.Unlock()
	l.goesOn()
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
