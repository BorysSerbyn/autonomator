package sequencer

import (
	"cmp"
	"slices"
	"time"
)

const WaitsAtMost = time.Second

var laterKinds = [...]Kind{Evaluator, Actuator, Reporter}

type limit struct {
	since   [kinds]time.Time
	overdue [kinds]bool
	watched bool
}

func (s *Sequencer) waitedLongEnough(kind Kind) bool {
	return s.limit.overdue[kind] && !s.left(Builder)
}

func (s *Sequencer) holdsNoLongerThanTheLimit() {
	for _, kind := range laterKinds {
		switch since := &s.limit.since[kind]; {
		case s.left(Builder) || !s.waits(kind) && !(kind == Evaluator && s.evaluators.working):
			*since, s.limit.overdue[kind] = time.Time{}, false
		case since.IsZero():
			*since = time.Now()
		}
	}
	if next := s.nextPastTheLimit(); !next.IsZero() && !s.limit.watched {
		s.limit.watched = true
		time.AfterFunc(time.Until(next), s.letsGoWhatWaitedLongEnough)
	}
}

func (s *Sequencer) nextPastTheLimit() (at time.Time) {
	for _, kind := range laterKinds {
		if since := s.limit.since[kind]; !since.IsZero() && !s.limit.overdue[kind] {
			if past := since.Add(cmp.Or(s.WaitsAtMost, WaitsAtMost)); at.IsZero() || past.Before(at) {
				at = past
			}
		}
	}
	return at
}

func (s *Sequencer) letsGoWhatWaitedLongEnough() {
	s.mu.Lock()
	s.limit.watched = false
	for _, kind := range laterKinds {
		if since := s.limit.since[kind]; !since.IsZero() && time.Since(since) >= cmp.Or(s.WaitsAtMost, WaitsAtMost) {
			s.limit.overdue[kind] = true
		}
	}
	if slices.Contains(s.limit.overdue[:], true) {
		for _, h := range s.hooks {
			if h.run != nil && h.run.kind == Controller {
				s.isLate(h.run)
			}
		}
	}
	s.mu.Unlock()
	s.goesOn()
}
