package evaluating

import (
	"fmt"
	"reflect"
	"slices"
	"sync/atomic"
	"time"
)

type Listener interface{ Name() string }

type Heard interface {
	Name() string
	Wired() Wiring
	With() any
	Wires(as Wiring) (newcomers []Listener)
}

type Wiring struct {
	Hears   []Trigger
	HeardBy []Listener
	Step    int
	Along   any
}

func (w Wiring) Same(as Wiring) bool {
	return w.Along == as.Along && w.Step == as.Step && slices.Equal(w.HeardBy, as.HeardBy) && slices.Equal(w.Hears, as.Hears)
}

type Output[V any] struct {
	name  string
	works Function[V]
	last  atomic.Pointer[putOut[V]]
	wired atomic.Pointer[Wiring]
}

type putOut[V any] struct {
	is   V
	at   time.Time
	gone bool
	with any
}

func NewOutput[V any](name string, works Function[V]) *Output[V] {
	return &Output[V]{name: name, works: works}
}

func (o *Output[V]) Name() string { return o.name }

func (o *Output[V]) Triggers() []Trigger { return []Trigger{{Output: o}} }

func (o *Output[V]) Given(look *Look) (is V, known bool) {
	if look == nil {
		is, _, known = o.Last()
		return is, known
	}
	if seen, looked := look.seen[o]; looked {
		is, _ = seen.(V)
		return is, true
	}
	if look.seen == nil {
		look.seen = map[Heard]any{}
	}
	is, known = o.works.Given(look)
	look.seen[o] = is
	return is, known
}

func (o *Output[V]) Last() (is V, at time.Time, known bool) {
	if last := o.last.Load(); last != nil && !last.gone {
		return last.is, last.at, true
	}
	return is, at, false
}

func (o *Output[V]) With() any {
	if last := o.last.Load(); last != nil {
		return last.with
	}
	return nil
}

func (o *Output[V]) Keeps(with any) {
	now := *o.last.Load()
	now.with = with
	o.last.Store(&now)
}

func (o *Output[V]) Wired() Wiring {
	if w := o.wired.Load(); w != nil {
		return *w
	}
	return Wiring{}
}

func (o *Output[V]) Wires(as Wiring) (newcomers []Listener) {
	was := o.Wired().HeardBy
	o.wired.Store(&as)
	return slices.DeleteFunc(slices.Clone(as.HeardBy), func(l Listener) bool { return slices.Contains(was, l) })
}

type Moved[V any] struct {
	Was, Is   V
	WasAt, At time.Time
	Gone      bool
}

func (o *Output[V]) WorksOut() (to Moved[V], moved bool, err error) {
	is, known, err := o.tries()
	was := o.last.Load()
	stands := was != nil && !was.gone
	to.At = time.Now()
	var with any
	if was != nil {
		to.Was, to.WasAt, with = was.is, was.at, was.with
	}
	switch {
	case !known && !stands, known && stands && Same(was.is, is):
		return to, false, err
	case !known:
		o.last.Store(&putOut[V]{was.is, was.at, true, with})
		to.Gone = true
		return to, true, err
	}
	to.Is = is
	o.last.Store(&putOut[V]{is: is, at: to.At, with: with})
	return to, true, nil
}

func (o *Output[V]) tries() (is V, known bool, err error) {
	defer func() {
		if failed := recover(); failed != nil {
			known, err = false, fmt.Errorf("%v", failed)
		}
	}()
	is, known = o.works.Given(nil)
	return is, known, nil
}

func Same[V any](a, b V) bool {
	if own, compares := any(a).(interface{ Same(as V) bool }); compares {
		return own.Same(b)
	}
	return reflect.DeepEqual(a, b)
}
