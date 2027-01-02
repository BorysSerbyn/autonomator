package existing

import (
	"maps"
	"slices"
	"sync/atomic"
)

type Thing interface {
	comparable
	Key() string
}

type Things[T Thing] interface {
	At(key string) T
	All() []T
}

type List[T Thing] struct {
	is    atomic.Pointer[held[T]]
	tells func(moved []string)
}

type held[T Thing] struct {
	byKey   map[string]T
	ordered []T
}

func Only[T Thing](n T) *List[T] {
	l := &List[T]{}
	l.is.Store(&held[T]{map[string]T{n.Key(): n}, []T{n}})
	return l
}

func (l *List[T]) At(key string) T { return l.is.Load().byKey[key] }

func (l *List[T]) All() []T { return l.is.Load().ordered }

func (l *List[T]) Tells(tells func(moved []string)) { l.tells = tells }

func (l *List[T]) Becomes(byKey map[string]T) (changed bool) {
	var moved []string
	was, is := l.is.Load(), &held[T]{byKey: byKey}
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		is.ordered = append(is.ordered, byKey[key])
		if was.byKey[key] != byKey[key] {
			moved = append(moved, key)
		}
	}
	for _, n := range was.ordered {
		if _, there := byKey[n.Key()]; !there {
			moved = append(moved, n.Key())
		}
	}
	if len(moved) == 0 {
		return false
	}
	l.is.Store(is)
	if l.tells != nil {
		l.tells(moved)
	}
	return true
}
