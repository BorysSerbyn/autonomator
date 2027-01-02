package sequencer

import "slices"

var looksOnceForAll = [kinds]bool{Evaluator: true, Sensor: true, Asked: true}

func (n newcomer) firstHears() (evs []Event) {
	if looksOnceForAll[n.hook.Kind()] {
		return []Event{{Says: JustSubscribed{}}}
	}
	for _, t := range n.to {
		evs = append(evs, Event{Stream: t.From, About: t.What})
	}
	return evs
}

type yetToLook map[Hook]bool

func (s *Sequencer) knowsWhoHasYetToLook(were map[Hook][]Topic) {
	if s.yetToLook == nil {
		s.yetToLook = yetToLook{}
	}
	for h, was := range were {
		switch {
		case s.hears[h] == nil:
			delete(s.yetToLook, h)
		case was == nil && h.Kind() == Evaluator:
			s.yetToLook[h] = true
		}
	}
}

func (s *Sequencer) takesAlongAllThatWaits(h *hookNow, w *waiting) {
	if !looksOnceForAll[h.kind] {
		return
	}
	itsFirstLook := s.yetToLook[w.to] && w.events[0].JustSubscribed()
	delete(s.yetToLook, w.to)
	w.events = slices.Clip(w.events)
	left := h.line[:0:0]
	for _, other := range h.line {
		if other.to != w.to {
			left = append(left, other)
			continue
		}
		if itsFirstLook {
			other.because = nil
		}
		w.events = append(w.events, other.events...)
		w.joins(other)
	}
	h.line = left
}
