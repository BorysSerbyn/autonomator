package sequencer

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

type Sequencer struct {
	Stands      func(h Hook) bool
	StuckOrNot  func(hook string)
	Between     func(do func())
	Changes     string
	WhatsOver   Event
	Going       *going.Count
	WaitsAtMost time.Duration

	mu    sync.Mutex
	ctx   context.Context
	began time.Time
	subscriptions
	taken      int
	offered    [kinds][]*waiting
	offering   [kinds]*waiting
	going      bool
	hooks      map[string]*hookNow
	inLine     [kinds]inSteps
	busy       [kinds]int
	evaluators evaluators
	yetToLook  yetToLook
	limit      limit
	moved      chan struct{}
	closing    bool
	closed     bool
}

type waiting struct {
	to        Hook
	newcomers []Hook
	events    []Event
	again     bool
	because   []*passing.Change
	awaited   awaited
	came      int
}

func (w *waiting) isTheSame(as *waiting) bool {
	return w.to == as.to && w.again == as.again && slices.EqualFunc(w.events, as.events, Event.IsTheSame)
}

func (w *waiting) isTheNextTickAfter(one *waiting) bool {
	if w.to == nil || w.to != one.to || w.to.Kind() != Sensor || w.again != one.again {
		return false
	}
	_, ticked := isATick(w.events)
	was, waits := isATick(one.events)
	return ticked && waits && !was.ComesBack()
}

func isATick(evs []Event) (occurrence.Tick, bool) {
	if len(evs) != 1 {
		return occurrence.Tick{}, false
	}
	return occurrence.TickOf(evs[0])
}

func (w *waiting) joins(as *waiting) {
	w.because = passing.Joined(w.because, as.because)
	w.awaited.byAll(as.awaited)
	as.awaited.ended(nil)
}

func addsTo(line []*waiting, w *waiting) []*waiting {
	if at := slices.IndexFunc(line, w.isTheSame); at >= 0 {
		line[at].joins(w)
		return line
	}
	if at := slices.IndexFunc(line, w.isTheNextTickAfter); at >= 0 {
		w.joins(line[at])
		line[at] = w
		return line
	}
	return append(line, w)
}

type hookNow struct {
	name   string
	kind   Kind
	run    *run
	line   []*waiting
	inLine bool
	step   int
	again  *time.Timer
	stuck  bool
}

type run struct {
	kind      Kind
	because   []*passing.Change
	awaited   awaited
	late      bool
	countdown *time.Timer
	again     time.Duration
}

func (s *Sequencer) RunsUnder(ctx context.Context) {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	context.AfterFunc(ctx, func() {
		s.triesNothingAgain()
		s.goesOn()
	})
}

func (s *Sequencer) Takes(by context.Context, evs ...Event) { s.takes(by, nil, false, evs) }

func (s *Sequencer) takes(by context.Context, asks awaited, again bool, evs []Event) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		asks.ended(ErrDropped)
		return
	}
	s.taken++
	who, because := whoAwaits(by, asks), s.because(by, evs)
	s.holdsTheNewcomers(because, who)
	var handOn []func()
	for _, ev := range evs {
		for kind := range s.kindsThatHear(ev) {
			s.holds(kind, &waiting{events: []Event{ev}, again: again, because: because}, who)
		}
		for _, h := range s.heardBy[Topic{From: ev.Stream}] {
			if h.Kind() == Stream {
				handOn = append(handOn, func() { _ = h.Fire(by, Fired{Observed: []Event{ev}}) })
			}
		}
	}
	who.ended(nil)
	s.mu.Unlock()
	asks.ended(nil)
	for _, hands := range handOn {
		hands()
	}
	if r := runIn(by); r == nil || r.kind != Evaluator {
		s.goesOn()
	}
}

func (s *Sequencer) because(by context.Context, evs []Event) []*passing.Change {
	if r := runIn(by); r != nil && r.kind == Evaluator {
		return slices.Clip(r.because)
	}
	var of []string
	for _, ev := range evs {
		if ev.Stream != s.Changes {
			return nil
		}
		for _, p := range ev.Parts {
			if s.anEvaluatorHears(Topic{ev.Stream, p.Name}) {
				of = append(of, p.Name)
			}
		}
	}
	s.began = occurrence.Later(time.Now(), s.began.Add(1))
	return []*passing.Change{{Began: s.began, Because: passing.WhatCaused(by), Of: of}}
}

func (s *Sequencer) holds(kind Kind, w *waiting, who awaited) {
	w.came = s.taken
	w.awaited.byAll(who)
	s.offered[kind] = addsTo(s.offered[kind], w)
}

func (s *Sequencer) holdsTheNewcomers(because []*passing.Change, who awaited) {
	for kind, hooks := range s.newcomers {
		if len(hooks) > 0 {
			w := &waiting{newcomers: hooks, events: []Event{{Type: JustSubscribed}}, because: because, came: s.taken}
			w.awaited.byAll(who)
			s.offered[kind] = append(s.offered[kind], w)
		}
	}
	s.newcomers = [kinds][]Hook{}
}

func (s *Sequencer) offers(kind Kind) {
	w := s.offered[kind][0]
	s.offered[kind][0] = nil
	s.offered[kind], s.offering[kind] = s.offered[kind][1:], w
	to := w.newcomers
	if to == nil {
		for h := range s.hearing(w.events[0], kind) {
			to = append(to, h)
		}
	}
	s.mu.Unlock()
	to = slices.DeleteFunc(to, func(h Hook) bool { return !h.Wants(w.events[0], w.again) })
	s.mu.Lock()
	for _, h := range to {
		s.waitsInLine(&waiting{to: h, events: w.events, again: w.again, because: w.because}, w.awaited)
	}
	s.offering[kind] = nil
	w.awaited.ended(nil)
}

func (s *Sequencer) waitsInLine(w *waiting, who awaited) {
	w.awaited.byAll(who)
	if s.closed {
		w.awaited.ended(ErrDropped)
		return
	}
	h := s.hooks[w.to.Name()]
	if h == nil {
		if s.hooks == nil {
			s.hooks = map[string]*hookNow{}
		}
		h = &hookNow{name: w.to.Name()}
		s.hooks[h.name] = h
	}
	if h.stuck {
		w.awaited.ended(h.isStuck())
	}
	if h.run != nil {
		h.run.awaited.byWhoFollows(w.awaited)
	}
	h.line = addsTo(h.line, w)
	s.waitsForItsTurn(h)
}

func (s *Sequencer) waitsForItsTurn(h *hookNow) {
	if h.run != nil || len(h.line) == 0 {
		return
	}
	s.noLongerWaits(h)
	h.kind, h.step, h.inLine = h.line[0].to.Kind(), s.steps[h.line[0].to], true
	s.inLine[h.kind].add(h)
}

func (s *Sequencer) noLongerWaits(h *hookNow) {
	if h.inLine {
		delete(s.inLine[h.kind][h.step], h)
		h.inLine = false
	}
}

func (h *hookNow) isStuck() error { return fmt.Errorf("can't %s: %w", h.name, ErrStuck) }

func (s *Sequencer) fires(h *hookNow) {
	w := s.takesUp(h)
	s.Going.Go(func() { s.finished(h, w, s.runs(h, w)) })
}

func (s *Sequencer) takesUp(h *hookNow) *waiting {
	s.noLongerWaits(h)
	w := h.line[0]
	h.line[0] = nil
	h.line = h.line[1:]
	s.takesAlongAllThatWaits(h, w)
	h.run = &run{kind: h.kind, because: w.because, awaited: w.awaited}
	s.busy[h.kind]++
	s.triesNoLater(h)
	return w
}

func (s *Sequencer) runs(h *hookNow, w *waiting) error {
	if !s.Stands(w.to) {
		return errGone
	}
	s.getsStuckAfter(w.to.AtMost(), h, h.run)
	ctx := passing.Because(in(s.runsUnder(), h.run), w.because)
	return w.to.Fire(ctx, Fired{Observed: w.events, Because: w.because, again: &h.run.again})
}

func (s *Sequencer) finished(h *hookNow, w *waiting, err error) {
	s.mu.Lock()
	r, wasStuck := h.run, h.stuck
	if r.again > 0 && !s.stops() {
		s.triesLater(h, &waiting{to: w.to, events: w.events, again: w.again, because: w.because}, r.again)
	}
	s.isDone(h, err)
	s.mu.Unlock()
	s.goesOn()
	if wasStuck {
		s.StuckOrNot(h.name)
	}
}

func (s *Sequencer) isDone(h *hookNow, err error) {
	r := h.run
	h.run, h.stuck = nil, false
	s.isLate(r)
	if r.countdown != nil {
		r.countdown.Stop()
	}
	r.awaited.ended(err)
	s.waitsForItsTurn(h)
	s.forgetsIfDone(h)
}

func (s *Sequencer) isLate(r *run) {
	if !r.late {
		r.late = true
		s.busy[r.kind]--
	}
}

func (s *Sequencer) forgetsIfDone(h *hookNow) {
	if h.run == nil && len(h.line) == 0 && h.again == nil {
		delete(s.hooks, h.name)
	}
}

func (s *Sequencer) runsUnder() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cmp.Or(s.ctx, context.Background())
}

func (s *Sequencer) stops() bool { return s.closing || s.ctx != nil && s.ctx.Err() != nil }

func (s *Sequencer) triesLater(h *hookNow, w *waiting, after time.Duration) {
	s.Going.Begins()
	var again *time.Timer
	again = time.AfterFunc(after, func() {
		defer s.Going.Ends()
		s.mu.Lock()
		if h.again == again {
			h.again = nil
			s.waitsInLine(w, nil)
		}
		s.mu.Unlock()
		s.goesOn()
	})
	h.again = again
}

func (s *Sequencer) triesNoLater(h *hookNow) {
	if h.again != nil && h.again.Stop() {
		s.Going.Ends()
	}
	h.again = nil
}

func (s *Sequencer) triesNothingAgain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.hooks {
		s.triesNoLater(h)
		s.forgetsIfDone(h)
	}
}

func (s *Sequencer) Busy(hook string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hooks[hook].atWork()
}

func (h *hookNow) atWork() bool { return h != nil && (h.run != nil || len(h.line) > 0) }

func (s *Sequencer) Close() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.triesNothingAgain()
	s.goesOn()
	for !s.hasClosed() {
		s.Going.Wait()
	}
}

func (s *Sequencer) hasClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = s.closed || !s.Going.Any()
	return s.closed
}
