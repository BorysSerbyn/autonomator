package engine

import (
	"reflect"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type audience int

const (
	anyone audience = iota
	itsOwn
	theStatusOnly
)

type change struct {
	part string
	to   audience
}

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

func (g *graph) sayingOf(n statustree.Node) func(audience) {
	return func(to audience) { g.writer.says(n.Key(), to) }
}

func (g *graph) hearsItsValues(of thing) {
	says := g.sayingOf(of)
	eachValue(reflect.ValueOf(of).Elem(), says)
	for _, s := range of.tendedBy().streams {
		eachValue(reflect.ValueOf(s).Elem(), says)
	}
}

func eachValue(in reflect.Value, says func(audience)) {
	if in.Kind() != reflect.Struct {
		return
	}
	if f, is := reflect.NewAt(in.Type(), in.Addr().UnsafePointer()).Interface().(tells); is {
		f.toldBy(says)
		return
	}
	for i := range in.NumField() {
		eachValue(in.Field(i), says)
	}
}

type archived interface{ Tells(says func()) }

func (g *graph) tells(of statustree.Node, kept archived, to audience) {
	says := g.sayingOf(of)
	kept.Tells(func() { says(to) })
}

func (g *graph) tellsWhatMoved[V any](of statustree.Node, kept archived, to audience, reads func() V) {
	says, was := g.sayingOf(of), reads()
	kept.Tells(func() {
		if is := reads(); !same(was, is) {
			was = is
			says(to)
		}
	})
}

func (w *writer) says(part string, to audience) {
	w.saying.Lock()
	defer w.saying.Unlock()
	if c := (change{part, to}); !slices.Contains(w.said, c) {
		w.said = append(w.said, c)
	}
}

func (w *writer) whatsSaid() []change {
	w.saying.Lock()
	defer w.saying.Unlock()
	said := w.said
	w.said = nil
	return said
}
