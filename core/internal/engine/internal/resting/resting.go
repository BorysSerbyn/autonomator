package resting

import (
	"iter"
	"slices"
)

type Lists[Of comparable] struct {
	of    map[string][]Of
	on    map[Of][]string
	moved []Of
}

func (l *Lists[Of]) RestsOn(of Of, pieces []string) {
	l.Forget(of)
	if len(pieces) == 0 {
		return
	}
	if l.of == nil {
		l.of, l.on = map[string][]Of{}, map[Of][]string{}
	}
	l.on[of] = pieces
	for _, piece := range pieces {
		l.of[piece] = append(l.of[piece], of)
	}
}

func (l *Lists[Of]) Forget(of Of) {
	for _, piece := range l.on[of] {
		if l.of[piece] = slices.DeleteFunc(l.of[piece], func(has Of) bool { return has == of }); len(l.of[piece]) == 0 {
			delete(l.of, piece)
		}
	}
	delete(l.on, of)
	l.moved = slices.DeleteFunc(l.moved, func(has Of) bool { return has == of })
}

func (l *Lists[Of]) Changed(pieces iter.Seq[string]) (someMoved bool) {
	for piece := range pieces {
		someMoved = l.Move(l.of[piece]...) || someMoved
	}
	return someMoved
}

func (l *Lists[Of]) Move(each ...Of) (someMoved bool) {
	for _, of := range each {
		if !slices.Contains(l.moved, of) {
			l.moved = append(l.moved, of)
		}
	}
	return len(each) > 0
}

func (l *Lists[Of]) Moved() []Of { return slices.Clone(l.moved) }
