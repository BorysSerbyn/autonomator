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
	for _, stream := range each {
		if !s.has[stream] {
			s.has[stream] = true
			s.moved = append(s.moved, stream)
		}
	}
}

func (s *streams) movedBack(each []string) {
	s.moving.Lock()
	defer s.moving.Unlock()
	s.moved = slices.DeleteFunc(s.moved, func(stream string) bool { return slices.Contains(each, stream) })
	for _, stream := range each {
		delete(s.has, stream)
		s.movedIn[stream] = s.writes + 1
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
	at := 0
	for stream, there := s.next(at); there; stream, there = s.next(at) {
		at++
		for _, l := range s.heardBy[stream] {
			if !heard[l] {
				heard[l] = true
				l.hears()
			}
		}
	}
	s.moving.Lock()
	defer s.moving.Unlock()
	moved, s.moved = s.moved, nil
	clear(s.has)
	s.writes++
	for _, stream := range moved {
		s.movedIn[stream] = s.writes
	}
	return moved
}

func (s *streams) Writes() int { return s.writes }

func (s *streams) MovedSince(writes int, each []string) bool {
	s.moving.Lock()
	defer s.moving.Unlock()
	return slices.ContainsFunc(each, func(stream string) bool { return s.movedIn[stream] > writes || s.has[stream] })
}

func (s *streams) Listens(by any, hears func(), to ...string) {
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
