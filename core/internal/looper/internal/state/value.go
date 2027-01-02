package state

import (
	"cmp"
	"reflect"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
)

type (
	Value[V any]      struct{ kept[V] }
	NamedValue[V any] struct{ kept[V] }
)

type kept[V any] struct {
	is     atomic.Pointer[V]
	stream string
	of     *owner
	alone  bool
}

type owner struct {
	thing string
	state *State
}

func (k *kept[V]) Triggers() []evaluating.Trigger { return []evaluating.Trigger{{Piece: k.stream}} }

func (*kept[V]) RestsOn() []evaluating.Trigger { return nil }

func (k *kept[V]) Given(*evaluating.Look) (*V, bool) { return k.Load(), true }

func (k *kept[V]) Load() *V { return k.is.Load() }

func (k *kept[V]) Starts(is *V) {
	if k.of != nil {
		panic(k.stream + " is kept already: what it starts from is set before that")
	}
	k.is.Store(is)
}

func (k *kept[V]) Holds(w Write, is V) error {
	k.Store(w, &is)
	if k.of == nil {
		return nil
	}
	return w.in.refused
}

func (k *kept[V]) Store(w Write, is *V) {
	if k.of == nil {
		k.is.Store(is)
		return
	}
	if !w.mayChange(k.stream, k.of) {
		return
	}
	was := k.is.Swap(is)
	if Same(was, is) {
		return
	}
	w.in.undoes = append(w.in.undoes, func() { k.is.Store(was) })
	w.in.moves(k.stream)
	if !k.alone {
		w.in.moves(k.of.thing)
	}
	for _, part := range partsThatDiffer(was, is) {
		w.in.moves(PartOf(k.of.thing, part))
	}
}

func Same[V any](a, b *V) bool {
	if a == nil || b == nil {
		return a == b
	}
	return evaluating.Same(*a, *b)
}

type inParts[V any] interface{ PartsSince(was V) []string }

func partsThatDiffer[V any](was, is *V) []string {
	now, before := *new(V), *new(V)
	if is != nil {
		now = *is
	}
	if was != nil {
		before = *was
	}
	if of, has := any(now).(inParts[V]); has {
		return of.PartsSince(before)
	}
	return nil
}

func PartOf(thing, name string) string { return thing + ": " + name }

type isState interface {
	belongs(of *owner, called string)
}

func (v *Value[V]) belongs(of *owner, called string) { v.stream, v.of = PartOf(of.thing, called), of }

func (v *NamedValue[V]) belongs(of *owner, called string) {
	v.stream, v.of, v.alone = PartOf(of.thing, called), of, true
}

type goesBy interface{ Called() string }

func (s *State) Keeps(values any, of, called string) {
	s.keeps(reflect.ValueOf(values).Elem(), &owner{of, s}, called)
}

func (s *State) keeps(in reflect.Value, of *owner, called string) {
	if in.Kind() != reflect.Struct {
		return
	}
	v := reflect.NewAt(in.Type(), in.Addr().UnsafePointer()).Interface()
	if value, is := v.(isState); is {
		if by, is := v.(goesBy); is {
			called = by.Called()
		}
		value.belongs(of, called)
		return
	}
	for i := range in.NumField() {
		name := called
		if field := in.Type().Field(i); !field.Anonymous {
			name = cmp.Or(called, field.Name)
		}
		s.keeps(in.Field(i), of, name)
	}
}
