package mainloop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

var (
	ErrDropped = errors.New("dropped before it ran")
	ErrStuck   = errors.New("it's stuck")
	errGone    = errors.New("its hook isn't there any more")
)

type Loop struct {
	Hearing     func(turn Turn, part string, each func(t Trigger))
	Stands      func(h Hook) bool
	StuckOrNot  func(hook string)
	Between     func(do func())
	OverIsPart  string
	Going       *going.Count
	WaitsAtMost time.Duration

	mu        sync.Mutex
	ctx       context.Context
	hooks     map[string]*hookNow
	changed   [turns]*changed
	waiting   [turns]inSteps
	overdue   [turns]inSteps
	busy      [turns]int
	pipes     pipes
	heldSince time.Time
	limited   bool
	built     chan struct{}
	closing   bool
	closed    bool
}

type hookNow struct {
	name  string
	run   *run
	waits []*event
	in    *inSteps
	step  int
	again *time.Timer
	stuck bool
}

type run struct {
	turn      Turn
	awaited   awaited
	late      bool
	countdown *time.Timer
	again     time.Duration
}

type event struct {
	to        Hook
	onlyIdle  bool
	inItsPace bool
	overdue   bool
	observed  []occurrence.Observed
	because   []*passing.Change
	byHand    bool
	awaited   awaited
}

func (e *event) absorbs(o *event) {
	e.to, e.byHand, e.overdue = o.to, e.byHand || o.byHand, e.overdue || o.overdue
	e.observed = append(e.observed, o.observed...)
	for _, c := range o.because {
		if !slices.Contains(e.because, c) {
			e.because = append(e.because, c)
		}
	}
	e.awaited.byAll(o.awaited)
	o.awaited.ended(nil)
}

type Given struct {
	To        Hook
	Observed  []occurrence.Observed
	ByHand    bool
	OnlyIdle  bool
	InItsPace bool
}

func (l *Loop) RunsUnder(ctx context.Context) {
	l.mu.Lock()
	l.ctx = ctx
	l.mu.Unlock()
	context.AfterFunc(ctx, func() {
		l.triesNothingAgain()
		l.goesOn()
	})
}

func (l *Loop) Gives(by context.Context, each ...Given) (ended func(ctx context.Context) error) {
	return l.gives(by, false, each)
}

func (l *Loop) GivesAndFollows(by context.Context, each ...Given) (ended func(ctx context.Context) error) {
	return l.gives(by, true, each)
}

func (l *Loop) gives(by context.Context, whatFollows bool, each []Given) (ended func(ctx context.Context) error) {
	w := newWaiter(whatFollows && runIn(by) == nil)
	l.arriveTogether(by, each, func(int) *waiter { return w })
	w.ends(nil)
	return w.wait
}

func (l *Loop) GivesEach(by context.Context, each ...Given) (ended func(ctx context.Context) []error) {
	waiters := make([]*waiter, len(each))
	for i := range each {
		waiters[i] = newWaiter(false)
	}
	l.arriveTogether(by, each, func(i int) *waiter { return waiters[i] })
	for _, w := range waiters {
		w.ends(nil)
	}
	return func(ctx context.Context) []error {
		errs := make([]error, len(each))
		for i, w := range waiters {
			errs[i] = w.wait(ctx)
		}
		return errs
	}
}

func (l *Loop) arriveTogether(by context.Context, each []Given, whoWaitsFor func(i int) *waiter) {
	l.mu.Lock()
	for i, g := range each {
		l.arrives(&event{to: g.To, onlyIdle: g.OnlyIdle, inItsPace: g.InItsPace, observed: g.Observed, byHand: g.ByHand, awaited: whoAwaits(by, whoWaitsFor(i), true)})
	}
	l.mu.Unlock()
	l.goesOn()
}

func (l *Loop) arrives(e *event) {
	h := l.hooks[e.to.Name()]
	if l.closed || e.onlyIdle && h != nil && (h.run != nil || len(h.waits) > 0) {
		e.awaited.ended(ErrDropped)
		return
	}
	if h == nil {
		if l.hooks == nil {
			l.hooks = map[string]*hookNow{}
		}
		h = &hookNow{name: e.to.Name()}
		l.hooks[h.name] = h
	}
	if h.stuck {
		e.awaited.ended(h.isStuck())
	}
	if e.inItsPace && h.isAtIt(e) {
		return
	}
	if h.run != nil {
		h.run.awaited.byWhoFollows(e.awaited)
	}
	if len(h.waits) > 0 && !e.to.Way().EachAlone {
		h.waits[0].absorbs(e)
	} else {
		h.waits = append(h.waits, e)
	}
	l.waitsForItsTurn(h)
}

func (h *hookNow) isAtIt(e *event) bool {
	switch {
	case len(h.waits) > 0:
		return false
	case h.run != nil:
		h.run.awaited.byAll(e.awaited)
	case h.again == nil:
		return false
	}
	e.awaited.ended(nil)
	return true
}

func (l *Loop) waitsForItsTurn(h *hookNow) {
	if h.run != nil || len(h.waits) == 0 {
		return
	}
	h.noLongerWaits()
	first := h.waits[0]
	turn := first.to.Way().Turn
	if h.in, h.step = &l.waiting[turn], 0; first.overdue {
		h.in = &l.overdue[turn]
	}
	if turn == Showing {
		h.step = first.to.Step()
	}
	h.in.add(h)
}

func (h *hookNow) noLongerWaits() {
	if h.in != nil {
		delete((*h.in)[h.step], h)
		h.in = nil
	}
}

func (h *hookNow) isStuck() error { return fmt.Errorf("can't %s: %w", h.name, ErrStuck) }

func (l *Loop) fires(h *hookNow) {
	e := l.takes(h)
	l.Going.Go(func() { l.finished(h, e, l.runs(h, e)) })
}

func (l *Loop) takes(h *hookNow) *event {
	h.noLongerWaits()
	e := h.waits[0]
	h.waits[0] = nil
	h.waits = h.waits[1:]
	h.run = &run{turn: e.to.Way().Turn, awaited: e.awaited}
	l.busy[h.run.turn]++
	l.triesNoLater(h)
	return e
}

func (l *Loop) runs(h *hookNow, e *event) error {
	if !l.Stands(e.to) {
		return errGone
	}
	l.getsStuckAfter(e.to.Way().AtMost, h, h.run)
	ctx := passing.Because(in(l.runsUnder(), h.run), e.because)
	return e.to.Fire(ctx, Fired{Observed: e.observed, ByHand: e.byHand, Because: e.because, again: &h.run.again})
}

func (l *Loop) finished(h *hookNow, e *event, err error) {
	l.mu.Lock()
	r, wasStuck := h.run, h.stuck
	if r.again > 0 && !l.stops() {
		l.triesLater(h, &event{to: e.to, observed: e.observed, byHand: e.byHand, because: e.because}, r.again)
	}
	l.isDone(h, err)
	l.mu.Unlock()
	l.goesOn()
	if wasStuck {
		l.StuckOrNot(h.name)
	}
}

func (l *Loop) isDone(h *hookNow, err error) {
	r := h.run
	h.run, h.stuck = nil, false
	if !r.late {
		l.busy[r.turn]--
	}
	if r.countdown != nil {
		r.countdown.Stop()
	}
	r.awaited.ended(err)
	l.waitsForItsTurn(h)
	l.saysWhenBuilt()
	l.forgetsIfDone(h)
}

func (l *Loop) forgetsIfDone(h *hookNow) {
	if h.run == nil && len(h.waits) == 0 && h.again == nil {
		delete(l.hooks, h.name)
	}
}

func (l *Loop) runsUnder() context.Context {
	l.mu.Lock()
	defer l.mu.Unlock()
	return cmp.Or(l.ctx, context.Background())
}

func (l *Loop) stops() bool { return l.closing || l.ctx != nil && l.ctx.Err() != nil }

func (l *Loop) triesLater(h *hookNow, e *event, after time.Duration) {
	l.Going.Begins()
	var again *time.Timer
	again = time.AfterFunc(after, func() {
		defer l.Going.Ends()
		l.mu.Lock()
		if h.again == again {
			h.again = nil
			l.arrives(e)
		}
		l.mu.Unlock()
		l.goesOn()
	})
	h.again = again
}

func (l *Loop) triesNoLater(h *hookNow) {
	if h.again != nil && h.again.Stop() {
		l.Going.Ends()
	}
	h.again = nil
}

func (l *Loop) triesNothingAgain() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, h := range l.hooks {
		l.triesNoLater(h)
		l.forgetsIfDone(h)
	}
}

func (l *Loop) Busy(hook string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.hooks[hook]
	return h != nil && (h.run != nil || len(h.waits) > 0)
}

func (l *Loop) Close() {
	l.mu.Lock()
	l.closing = true
	l.mu.Unlock()
	l.triesNothingAgain()
	l.goesOn()
	for !l.hasClosed() {
		l.Going.Wait()
	}
}

func (l *Loop) hasClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = l.closed || !l.Going.Any()
	return l.closed
}
