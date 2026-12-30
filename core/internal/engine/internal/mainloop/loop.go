package mainloop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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

	mu      sync.Mutex
	ctx     context.Context
	hooks   map[string]*hookNow
	changed [turns]*changed
	waiting [turns]map[*hookNow]bool
	busy    [turns]int
	pipes   pipes
	over    []*passing.Change
	looks   bool
	built   chan struct{}
	closing bool
	closed  bool
}

type hookNow struct {
	name  string
	run   *run
	waits []*event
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
	to       Hook
	asks     []ask
	wanted   bool
	onlyIdle bool
	observed []occurrence.Observed
	because  []*passing.Change
	byHand   bool
	until    time.Time
	awaited  awaited
}

type ask struct {
	trigger Trigger
	part    string
}

func (e *event) absorbs(o *event) {
	e.to, e.wanted, e.byHand = o.to, e.wanted || o.wanted, e.byHand || o.byHand
	e.asks = append(e.asks, o.asks...)
	e.observed = append(e.observed, o.observed...)
	e.because = append(e.because, o.because...)
	e.awaited.byAll(o.awaited)
	o.awaited.ended(nil)
	if o.until.Before(e.until) {
		e.until = o.until
	}
}

func (e *event) isWanted() bool {
	for _, a := range e.asks {
		if e.wanted {
			break
		}
		e.wanted = a.trigger.Hears(a.part)
	}
	return e.wanted
}

type Given struct {
	To       Hook
	Observed []occurrence.Observed
	ByHand   bool
	OnlyIdle bool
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
	r := runIn(by)
	w := newWaiter(whatFollows && r == nil)
	until := time.Now().Add(l.waitsAtMost())
	l.mu.Lock()
	for _, g := range each {
		e := &event{to: g.To, wanted: true, onlyIdle: g.OnlyIdle, observed: g.Observed, byHand: g.ByHand, until: until}
		if r != nil {
			e.awaited.byWhoFollows(r.awaited)
		}
		e.awaited.by(w, true)
		l.arrives(e)
	}
	l.mu.Unlock()
	l.goesOn()
	w.ends(nil)
	return w.wait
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

func (l *Loop) waitsForItsTurn(h *hookNow) {
	if h.run != nil || len(h.waits) == 0 {
		return
	}
	turn := h.waits[0].to.Way().Turn
	if l.waiting[turn] == nil {
		l.waiting[turn] = map[*hookNow]bool{}
	}
	l.waiting[turn][h] = true
}

func (h *hookNow) isStuck() error { return fmt.Errorf("can't %s: %w", h.name, ErrStuck) }

func (l *Loop) fires(turn Turn, h *hookNow) {
	delete(l.waiting[turn], h)
	e := h.waits[0]
	h.waits[0] = nil
	h.waits = h.waits[1:]
	h.run = &run{turn: turn, awaited: e.awaited}
	l.busy[turn]++
	if !e.wanted {
		l.mu.Unlock()
		wanted := e.isWanted()
		l.mu.Lock()
		if !wanted {
			l.isDone(h, nil)
			return
		}
	}
	l.triesNoLater(h)
	ctx := passing.Because(in(cmp.Or(l.ctx, context.Background()), h.run), e.because)
	l.Going.Go(func() { l.finished(h, e, l.runs(ctx, h, e)) })
}

func (l *Loop) runs(ctx context.Context, h *hookNow, e *event) error {
	if !l.Stands(e.to) {
		return errGone
	}
	l.getsStuckAfter(e.to.Way().AtMost, h, h.run)
	return e.to.Fire(ctx, Fired{Observed: e.observed, ByHand: e.byHand, again: &h.run.again})
}

func (l *Loop) finished(h *hookNow, e *event, err error) {
	l.mu.Lock()
	r, wasStuck := h.run, h.stuck
	if r.again > 0 && !l.stops() {
		l.triesLater(h, &event{to: e.to, wanted: true, observed: e.observed, byHand: e.byHand, because: e.because}, r.again)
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

func (l *Loop) stops() bool { return l.closing || l.ctx != nil && l.ctx.Err() != nil }

func (l *Loop) triesLater(h *hookNow, e *event, after time.Duration) {
	l.Going.Begins()
	var again *time.Timer
	again = time.AfterFunc(after, func() {
		defer l.Going.Ends()
		l.mu.Lock()
		if h.again == again {
			h.again = nil
			e.until = time.Now().Add(l.waitsAtMost())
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
