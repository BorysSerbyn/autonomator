package engine

import (
	"cmp"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type (
	value[V any]      struct{ kept[V] }
	namedValue[V any] struct{ kept[V] }
)

type kept[V any] struct {
	is     atomic.Pointer[V]
	stream string
	moved  func()
}

func (k *kept[V]) Triggers() []evaluating.Trigger { return []evaluating.Trigger{{Piece: k.stream}} }

func (*kept[V]) RestsOn() []evaluating.Trigger { return nil }

func (k *kept[V]) Given(*evaluating.Look) (*V, bool) { return k.Load(), true }

func (k *kept[V]) Load() *V { return k.is.Load() }

func (k *kept[V]) Store(v *V) { k.Swap(v) }

func (k *kept[V]) holds(v V) error {
	k.Store(&v)
	return nil
}

func (k *kept[V]) Swap(v *V) (was *V) {
	if was = k.is.Swap(v); k.moved != nil && !sameValue(was, v) {
		k.moved()
	}
	return was
}

func sameValue[V any](a, b *V) bool {
	if a == nil || b == nil {
		return a == b
	}
	return evaluating.Same(*a, *b)
}

type isState interface {
	isStateOf(thing, called string, moved func(streams ...string))
}

func (f *value[V]) isStateOf(thing, called string, moved func(streams ...string)) {
	f.stream = partOf(thing, called)
	f.moved = func() { moved(f.stream, thing) }
}

func (f *namedValue[V]) isStateOf(thing, called string, moved func(streams ...string)) {
	f.stream = partOf(thing, called)
	f.moved = func() { moved(f.stream) }
}

type goesBy interface{ name() string }

const (
	ofThing    = ": "
	theAppsKey = "core"
)

func partOf(thing, name string) string { return thing + ofThing + name }

func (g *graph) holdsState(in reflect.Value, thing, called string) {
	if in.Kind() != reflect.Struct {
		return
	}
	v := reflect.NewAt(in.Type(), in.Addr().UnsafePointer()).Interface()
	if f, is := v.(isState); is {
		if of, is := v.(goesBy); is {
			called = of.name()
		}
		f.isStateOf(thing, called, g.state.Moved)
		return
	}
	for i := range in.NumField() {
		name := called
		if of := in.Type().Field(i); !of.Anonymous {
			name = cmp.Or(called, of.Name)
		}
		g.holdsState(in.Field(i), thing, name)
	}
}

type archived interface{ Tells(says func()) }

func (g *graph) movesWith(kept archived, streams ...string) {
	kept.Tells(func() { g.state.Moved(streams...) })
}

func (g *graph) movesAs[V any](by statustree.Node, stream string, is func() V, to ...string) {
	was := is()
	g.state.Listens(by, func() {
		if now := is(); !evaluating.Same(was, now) {
			was = now
			g.state.Moved(stream)
		}
	}, to...)
}

func isKept[V any](is *V) bool { return is != nil }

type pointers[T comparable] []T

func (ps pointers[T]) Same(as pointers[T]) bool { return slices.Equal(ps, as) }

func (ps *pointers[T]) each() []T {
	if ps == nil {
		return nil
	}
	return *ps
}

type stamped[T any] struct {
	Value T
	For   string
	At    time.Time
}

func (s *stamped[T]) due(now time.Time, period time.Duration, readFor string) bool {
	return s == nil || s.For != readFor || now.Sub(s.At) >= period
}

func (s *stamped[T]) readOf(this string) (is T) {
	if s != nil && s.For == this {
		is = s.Value
	}
	return is
}

func (s stamped[T]) Same(as stamped[T]) bool {
	return s.For == as.For && evaluating.Same(s.Value, as.Value)
}
