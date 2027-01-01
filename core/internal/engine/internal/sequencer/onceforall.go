package sequencer

import "slices"

var eachIsItsOwnWork = [kinds]bool{Automator: true, Reporter: true}

type yetToLook map[Hook]bool

func (s *Sequencer) knowsWhoHasYetToLook(were map[Hook][]Topic) {
	if s.yetToLook == nil {
		s.yetToLook = yetToLook{}
	}
	for h, was := range were {
		switch {
		case s.hears[h] == nil:
			delete(s.yetToLook, h)
		case was == nil && looksAtHowThingsAre[h.Kind()]:
			s.yetToLook[h] = true
		}
	}
}

func (s *Sequencer) takesAlongAllThatWaits(h *hookNow, w *waiting) {
	if eachIsItsOwnWork[h.kind] {
		return
	}
	looksFirst := s.yetToLook[w.to] && w.events[0].Type == JustSubscribed
	delete(s.yetToLook, w.to)
	w.events = slices.Clip(w.events)
	left := h.line[:0:0]
	for _, other := range h.line {
		if other.to != w.to {
			left = append(left, other)
			continue
		}
		if looksFirst {
			other.because = nil
		}
		w.events = append(w.events, other.events...)
		w.joins(other)
	}
	h.line = left
}
