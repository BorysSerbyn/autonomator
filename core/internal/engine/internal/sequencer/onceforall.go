package sequencer

import "slices"

var eachIsItsOwnWork = [kinds]bool{Automator: true, Reporter: true}

func takesAlongAllThatWaits(h *hookNow, w *waiting) {
	if eachIsItsOwnWork[h.kind] {
		return
	}
	w.events = slices.Clip(w.events)
	left := h.line[:0:0]
	for _, other := range h.line {
		if other.to != w.to {
			left = append(left, other)
			continue
		}
		if w.firstLook {
			other.because = nil
		}
		w.events = append(w.events, other.events...)
		w.joins(other)
	}
	h.line = left
}
