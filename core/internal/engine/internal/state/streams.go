package state

import (
	"iter"
	"maps"
	"slices"
	"sync"
)

type streams struct {
	moving  sync.Mutex
	moved   []string
	has     map[string]bool
	writes  int
	movedIn map[string]int
	heardBy map[string][]*listener
	each    map[any][]*listener
}

type listener struct {
	to    []string
	hears func()
	left  bool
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
	if s.writes++; s.movedIn == nil {
		s.movedIn = map[string]int{}
	}
	for _, stream := range moved {
		s.movedIn[stream] = s.writes
	}
	return moved
}

func (s *streams) Writes() int { return s.writes }

func (s *streams) MovedSince(writes int, each []string) bool {
	return slices.ContainsFunc(each, func(stream string) bool { return s.movedIn[stream] > writes || s.has[stream] })
}

func (s *streams) Listens(by any, hears func(), to ...string) {
	if s.each == nil {
		s.heardBy, s.each = map[string][]*listener{}, map[any][]*listener{}
	}
	l := &listener{to: to, hears: hears}
	s.each[by] = append(s.each[by], l)
	for _, stream := range l.to {
		s.heardBy[stream] = append(s.heardBy[stream], l)
	}
}

func (s *streams) NoMoreOf(gone func(by any) bool) {
	s.ListenNoMore(slices.Values(slices.DeleteFunc(slices.Collect(maps.Keys(s.each)), func(by any) bool { return !gone(by) })))
}

func (s *streams) ListenNoMore[By any](these iter.Seq[By]) {
	left := map[string]bool{}
	for by := range these {
		for _, l := range s.each[by] {
			l.left = true
			for _, stream := range l.to {
				left[stream] = true
			}
		}
		delete(s.each, by)
	}
	for stream := range left {
		if s.heardBy[stream] = slices.DeleteFunc(s.heardBy[stream], func(l *listener) bool { return l.left }); len(s.heardBy[stream]) == 0 {
			delete(s.heardBy, stream)
		}
	}
}
