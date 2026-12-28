package engine

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type (
	value[V any]         struct{ kept[V] }
	ownValue[V any]      struct{ kept[V] }
	namedValue[V any]    struct{ kept[V] }
	followedValue[V any] struct{ kept[V] }
)

type kept[V any] struct {
	is    atomic.Pointer[V]
	piece string
	says  func()
}

func (k *kept[V]) Triggers() []evaluating.Trigger { return []evaluating.Trigger{{Piece: k.piece}} }

func (k *kept[V]) Given(*evaluating.Look) (*V, bool) { return k.Load(), true }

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
	return evaluating.Same(*a, *b)
}

type tells interface {
	toldBy(piece string, says func(change))
}

func (k *kept[V]) tellsAs(is change, says func(change)) {
	k.piece, k.says = is.piece, func() { says(is) }
}

func (f *value[V]) toldBy(piece string, says func(change)) { f.tellsAs(change{piece, anyone}, says) }
func (f *ownValue[V]) toldBy(piece string, says func(change)) {
	f.tellsAs(change{piece, itsOwn}, says)
}
func (f *namedValue[V]) toldBy(piece string, says func(change)) {
	f.tellsAs(change{piece, whoeverNamesIt}, says)
}
func (f *followedValue[V]) toldBy(piece string, says func(change)) {
	f.tellsAs(change{piece, whoeverFollowsIt}, says)
}

type goesBy interface{ name() string }

const ofThing = ": "

func partOf(thing, name string) string { return thing + ofThing + name }

func (c change) thing() string {
	thing, _, _ := strings.Cut(c.piece, ofThing)
	return thing
}

func (g *graph) eachValueSays(in reflect.Value, thing, called string) {
	if in.Kind() != reflect.Struct {
		return
	}
	v := reflect.NewAt(in.Type(), in.Addr().UnsafePointer()).Interface()
	if f, is := v.(tells); is {
		if of, is := v.(goesBy); is {
			called = of.name()
		}
		f.toldBy(partOf(thing, called), g.writer.says)
		return
	}
	for i := range in.NumField() {
		name := called
		if of := in.Type().Field(i); !of.Anonymous {
			name = cmp.Or(called, of.Name)
		}
		g.eachValueSays(in.Field(i), thing, name)
	}
}

type archived interface{ Tells(says func()) }

func (g *graph) tells(of statustree.Node, called string, kept archived, to audience) {
	is := change{partOf(of.Key(), called), to}
	kept.Tells(func() { g.writer.says(is) })
}

func (g *graph) tellsWhatMoved[V any](of statustree.Node, called string, kept archived, to audience, reads func() V) {
	is, was := change{partOf(of.Key(), called), to}, reads()
	kept.Tells(func() {
		if now := reads(); !evaluating.Same(was, now) {
			was = now
			g.writer.says(is)
		}
	})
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

func (s stamped[T]) Same(as stamped[T]) bool { return evaluating.Same(s.Value, as.Value) }
