package sequencer

import "context"

type Given struct {
	To        Hook
	ByHand    bool
	InItsPace bool
}

func (s *Sequencer) Gives(by context.Context, each ...Given) (ended func(ctx context.Context) error) {
	w := newWaiter(false)
	s.mu.Lock()
	who := whoAwaits(by, awaited{w})
	s.mu.Unlock()
	s.gives(who, each)
	w.ends(nil)
	return w.wait
}

func (s *Sequencer) gives(who awaited, each []Given) {
	s.mu.Lock()
	for _, g := range each {
		if h := s.hooks[g.To.Name()]; !g.InItsPace || !h.isAtIt(who) {
			s.waitsInLine(&waiting{to: g.To, byHand: g.ByHand}, who)
		}
	}
	who.ended(nil)
	s.mu.Unlock()
	s.goesOn()
}

func (h *hookNow) isAtIt(who awaited) bool {
	switch {
	case h == nil:
		return false
	case len(h.line) > 0:
		h.line[len(h.line)-1].awaited.byAll(who)
	case h.run != nil:
		h.run.awaited.byAll(who)
	}
	return true
}
