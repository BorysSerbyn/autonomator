package widening

import "slices"

type Streams[By comparable] struct{ over map[string][]stream[By] }

type stream[By comparable] struct {
	named string
	by    By
}

func (s *Streams[By]) Covers(by By, wider, narrower string) {
	if s.over == nil {
		s.over = map[string][]stream[By]{}
	}
	s.over[narrower] = append(s.over[narrower], stream[By]{wider, by})
}

func (s *Streams[By]) Over(narrower string) (wider []string) {
	for _, w := range s.over[narrower] {
		wider = append(wider, w.named)
	}
	return wider
}

func (s *Streams[By]) Forget(gone func(by By) bool) {
	for narrower, each := range s.over {
		if each = slices.DeleteFunc(each, func(w stream[By]) bool { return gone(w.by) }); len(each) == 0 {
			delete(s.over, narrower)
		} else {
			s.over[narrower] = each
		}
	}
}
