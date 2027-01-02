package sequencer

import "github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"

type evaluators struct {
	working   bool
	goThrough []*passing.Change
	over      []*passing.Change
}

func (s *Sequencer) evaluates() {
	for more := true; more; {
		s.Between(func() { more = s.evaluatesTheNext() })
	}
	s.goesOn()
}

func (s *Sequencer) evaluatesTheNext() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.offered[Evaluator]) > 0 && s.mayGo(Evaluator) {
		s.offers(Evaluator)
	}
	h := s.next(Evaluator)
	if h == nil {
		s.evaluators.working = false
		s.areOver()
		return false
	}
	w := s.takesUp(h)
	s.evaluators.goThrough = passing.Joined(s.evaluators.goThrough, w.because)
	s.mu.Unlock()
	err := s.runs(h, w)
	s.mu.Lock()
	s.isDone(h, err)
	return true
}

func (s *Sequencer) areOver() {
	if e := &s.evaluators; len(e.goThrough) > 0 && !s.left(Evaluator) {
		e.over, e.goThrough = append(e.over, e.goThrough...), nil
		for kind := range s.kindsThatHear(s.WhatsOver) {
			s.holds(kind, &waiting{events: []Event{s.WhatsOver}}, nil)
		}
	}
}

func (s *Sequencer) AnyOver() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.evaluators.over) > 0
}

func (s *Sequencer) TakesOutWhatsOver() (over []*passing.Change) {
	s.mu.Lock()
	defer s.mu.Unlock()
	over, s.evaluators.over = s.evaluators.over, nil
	return over
}
