package resting

import (
	"iter"
	"maps"
	"slices"
)

type Lists[Of comparable] struct {
	of    map[string]map[Of]bool
	on    map[Of][]string
	moved map[Of]bool
	since map[string]bool
}

func (l *Lists[Of]) RestsOn(of Of, pieces []string) {
	l.forget(of)
	if len(pieces) == 0 {
		return
	}
	if l.of == nil {
		l.of, l.on = map[string]map[Of]bool{}, map[Of][]string{}
	}
	l.on[of] = pieces
	for _, piece := range pieces {
		if l.of[piece] == nil {
			l.of[piece] = map[Of]bool{}
		}
		l.of[piece][of] = true
	}
	if slices.ContainsFunc(pieces, func(piece string) bool { return l.since[piece] }) {
		l.Move(slices.Values([]Of{of}))
	}
}

func (l *Lists[Of]) Forget(gone func(Of) bool) {
	for _, each := range []iter.Seq[Of]{maps.Keys(l.on), maps.Keys(l.moved)} {
		for of := range each {
			if gone(of) {
				l.forget(of)
			}
		}
	}
}

func (l *Lists[Of]) forget(of Of) {
	for _, piece := range l.on[of] {
		if delete(l.of[piece], of); len(l.of[piece]) == 0 {
			delete(l.of, piece)
		}
	}
	delete(l.on, of)
	delete(l.moved, of)
}

func (l *Lists[Of]) Changed(pieces iter.Seq[string]) (someMoved bool) {
	for piece := range pieces {
		if l.since != nil {
			l.since[piece] = true
		}
		someMoved = l.Move(maps.Keys(l.of[piece])) || someMoved
	}
	return someMoved
}

func (l *Lists[Of]) Move(each iter.Seq[Of]) (someMoved bool) {
	for of := range each {
		if l.moved == nil {
			l.moved = map[Of]bool{}
		}
		l.moved[of], someMoved = true, true
	}
	return someMoved
}

func (l *Lists[Of]) Renews() (moved []Of) {
	l.since = map[string]bool{}
	return slices.Collect(maps.Keys(l.moved))
}

func (l *Lists[Of]) HasMoved(of Of) bool { return l.moved[of] }

func (l *Lists[Of]) Renewed() (someMovedAgain bool) {
	l.since = nil
	return len(l.moved) > 0
}
