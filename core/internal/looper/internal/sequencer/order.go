package sequencer

import "slices"

type Kind int

const (
	Builder Kind = iota
	Sensor
	Asked
	Automator
	Unawaited
	Controller
	Evaluator
	Actuator
	Reporter
	kinds
)

var waitsFor = [kinds][]Kind{
	Sensor:     {Builder},
	Asked:      {Builder},
	Automator:  {Builder},
	Unawaited:  {Builder},
	Controller: {Builder},
	Evaluator:  {Builder, Asked, Controller},
	Actuator:   {Builder, Asked, Controller, Evaluator},
	Reporter:   {Builder, Asked, Controller, Evaluator},
}

func (s *Sequencer) mayGo(kind Kind) bool {
	return s.stops() || !slices.ContainsFunc(waitsFor[kind], s.left) || s.waitedLongEnough(kind)
}

func (s *Sequencer) left(kind Kind) bool { return s.busy[kind] > 0 || s.waits(kind) }

func (s *Sequencer) waits(kind Kind) bool {
	return s.offering[kind] != nil || len(s.offered[kind]) > 0 || s.inLine[kind].lowest() != nil
}

func (s *Sequencer) next(kind Kind) *hookNow {
	if s.mayGo(kind) {
		return s.inLine[kind].lowest()
	}
	return nil
}

func (s *Sequencer) goesOn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.going {
		return
	}
	s.going = true
	s.Going.Begins()
	for s.goesOnWithTheNext() {
	}
	s.Going.Ends()
	s.going = false
	if !s.evaluators.working && s.mayGo(Evaluator) && s.left(Evaluator) {
		s.evaluators.working = true
		s.Going.Go(s.evaluates)
	}
	s.holdsNoLongerThanTheLimit()
	s.saysItMoved()
}

func (s *Sequencer) goesOnWithTheNext() bool {
	for kind := Builder; kind < kinds; kind++ {
		if kind == Evaluator || !s.mayGo(kind) {
			continue
		}
		if len(s.offered[kind]) > 0 {
			s.offers(kind)
			return true
		}
		if h := s.next(kind); h != nil {
			s.fires(h)
			return true
		}
	}
	return false
}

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
