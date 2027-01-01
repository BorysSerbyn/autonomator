package state

import (
	"slices"
	"sync"
)

type streams struct {
	moving  sync.Mutex
	moved   []string
	has     map[string]bool
	heardBy map[string][]*listener
	each    map[any][]*listener
}

type listener struct {
	to    []string
	hears func()
}

func (s *streams) Moved(each ...string) {
	s.moving.Lock()
	defer s.moving.Unlock()
	if s.has == nil {
		s.has = map[string]bool{}
	}
	for _, stream := range each {
		if !s.has[stream] {
			s.has[stream] = true
			s.moved = append(s.moved, stream)
		}
	}
}

func (s *streams) next(at int) (stream string, there bool) {
	s.moving.Lock()
	defer s.moving.Unlock()
	if at < len(s.moved) {
		return s.moved[at], true
	}
	return "", false
}

func (s *streams) passedOn() (moved []string) {
	heard := map[*listener]bool{}
	for at := 0; ; at++ {
		stream, there := s.next(at)
		if !there {
			break
		}
		for _, l := range s.heardBy[stream] {
			if !heard[l] {
				heard[l] = true
				l.hears()
			}
		}
	}
	s.moving.Lock()
	defer s.moving.Unlock()
	moved, s.moved, s.has = s.moved, nil, nil
	return moved
}

func (s *streams) Listens(by any, hears func(), to ...string) {
	if s.each == nil {
		s.heardBy, s.each = map[string][]*listener{}, map[any][]*listener{}
	}
	l := &listener{slices.Compact(slices.Sorted(slices.Values(to))), hears}
	s.each[by] = append(s.each[by], l)
	for _, stream := range l.to {
		s.heardBy[stream] = append(s.heardBy[stream], l)
	}
}

func (s *streams) ListensNoMore(by any) {
	for _, l := range s.each[by] {
		for _, stream := range l.to {
			if s.heardBy[stream] = slices.DeleteFunc(s.heardBy[stream], func(is *listener) bool { return is == l }); len(s.heardBy[stream]) == 0 {
				delete(s.heardBy, stream)
			}
		}
	}
	delete(s.each, by)
}

func (s *streams) NoMoreOf(gone func(by any) bool) {
	for by := range s.each {
		if gone(by) {
			s.ListensNoMore(by)
		}
	}
}
