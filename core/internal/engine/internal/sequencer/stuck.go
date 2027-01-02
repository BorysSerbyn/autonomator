package sequencer

import "time"

const sleepCountsFor = time.Second

func (s *Sequencer) getsStuckAfter(atMost time.Duration, h *hookNow, r *run) {
	if atMost == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r.atMost = atMost
	s.countsDown(atMost, h, r)
}

func (s *Sequencer) countsDown(left time.Duration, h *hookNow, r *run) {
	step := min(left, sleepCountsFor)
	r.countdown = time.AfterFunc(step, func() {
		if s.runsOut(left-step, h, r) {
			s.goesOn()
			s.StuckOrNot(h.name)
		}
	})
}

func (s *Sequencer) runsOut(left time.Duration, h *hookNow, r *run) (stuck bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case h.run != r:
		return false
	case left > 0:
		s.countsDown(left, h, r)
		return false
	}
	h.stuck = true
	r.awaited.ended(h.isStuck())
	for _, e := range h.line {
		e.awaited.ended(h.isStuck())
	}
	s.isLate(r)
	return true
}

func (s *Sequencer) StuckPast(hook string) (atMost time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h := s.hooks[hook]; h != nil && h.stuck {
		return h.run.atMost
	}
	return 0
}
