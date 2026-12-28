package engine

import (
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type (
	value[V any]      struct{ kept[V] }
	ownValue[V any]   struct{ kept[V] }
	shownValue[V any] struct{ kept[V] }
)

type kept[V any] struct {
	is   atomic.Pointer[V]
	says func()
}

func (k *kept[V]) Load() *V { return k.is.Load() }

func (k *kept[V]) Store(v *V) { k.Swap(v) }

func (k *kept[V]) holds(v V) error {
	k.Store(&v)
	return nil
}

func (k *kept[V]) Swap(v *V) (was *V) {
	if was = k.is.Swap(v); k.says != nil && !sameValue(was, v) {
		k.says()
	}
	return was
}

func sameValue[V any](a, b *V) bool {
	if a == nil || b == nil {
		return a == b
	}
	if own, has := any(*a).(compares[V]); has {
		return own.same(*b)
	}
	return reflect.DeepEqual(a, b)
}

type tells interface {
	toldBy(says func(to audience))
}

func (f *value[V]) toldBy(says func(audience))      { f.says = func() { says(anyone) } }
func (f *ownValue[V]) toldBy(says func(audience))   { f.says = func() { says(itsOwn) } }
func (f *shownValue[V]) toldBy(says func(audience)) { f.says = func() { says(theStatusOnly) } }

type heardByName interface{ name() string }

func partOf(thing, name string) string { return thing + ": " + name }

func (g *graph) sayingOf(part string) func(audience) {
	return func(to audience) { g.writer.says(part, to) }
}

func (g *graph) eachValueSays(in reflect.Value, thing string) {
	if in.Kind() != reflect.Struct {
		return
	}
	v := reflect.NewAt(in.Type(), in.Addr().UnsafePointer()).Interface()
	if f, is := v.(tells); is {
		part := thing
		if named, is := v.(heardByName); is {
			part = partOf(thing, named.name())
		}
		f.toldBy(g.sayingOf(part))
		return
	}
	for i := range in.NumField() {
		g.eachValueSays(in.Field(i), thing)
	}
}

type archived interface{ Tells(says func()) }

func (g *graph) tells(of statustree.Node, kept archived, to audience) {
	says := g.sayingOf(of.Key())
	kept.Tells(func() { says(to) })
}

func (g *graph) tellsWhatMoved[V any](of statustree.Node, kept archived, to audience, reads func() V) {
	says, was := g.sayingOf(of.Key()), reads()
	kept.Tells(func() {
		if is := reads(); !same(was, is) {
			was = is
			says(to)
		}
	})
}

func same(a, b any) bool { return reflect.DeepEqual(a, b) }

type compares[A any] interface{ same(as A) bool }

type pointers[T comparable] []T

func (ps pointers[T]) same(as pointers[T]) bool { return slices.Equal(ps, as) }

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

func (s stamped[T]) same(as stamped[T]) bool { return same(s.Value, as.Value) }
