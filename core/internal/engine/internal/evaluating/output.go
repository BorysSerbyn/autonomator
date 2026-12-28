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
	Inputs() []Trigger
	HeardBy() []Listener
	Subscribes(by []Listener) (added []Listener)
	Step() int
	IsAtStep(step int)
}

type Output[V any] struct {
	name    string
	works   Function[V]
	last    atomic.Pointer[putOut[V]]
	heardBy atomic.Pointer[[]Listener]
	step    atomic.Int32
}

type putOut[V any] struct {
	is V
	at time.Time
}

func NewOutput[V any](name string, works Function[V]) *Output[V] {
	return &Output[V]{name: name, works: works}
}

func (o *Output[V]) Name() string { return o.name }

func (o *Output[V]) Inputs() (once []Trigger) {
	for _, t := range o.works.Triggers() {
		if !slices.Contains(once, t) {
			once = append(once, t)
		}
	}
	return once
}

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
	if last := o.last.Load(); last != nil {
		return last.is, last.at, true
	}
	return is, at, false
}

func (o *Output[V]) Step() int { return int(o.step.Load()) }

func (o *Output[V]) IsAtStep(step int) { o.step.Store(int32(step)) }

func (o *Output[V]) HeardBy() []Listener {
	if by := o.heardBy.Load(); by != nil {
		return *by
	}
	return nil
}

func (o *Output[V]) Subscribes(by []Listener) (added []Listener) {
	was := o.HeardBy()
	if slices.Equal(was, by) {
		return nil
	}
	o.heardBy.Store(&by)
	return slices.DeleteFunc(slices.Clone(by), func(l Listener) bool { return slices.Contains(was, l) })
}

type Moved[V any] struct {
	Was, Is V
	At      time.Time
	Gone    bool
}

func (o *Output[V]) WorksOut() (to Moved[V], moved bool, err error) {
	is, known, err := o.tries()
	was := o.last.Load()
	to.At = time.Now()
	if was != nil {
		to.Was = was.is
	}
	switch {
	case !known && was == nil, known && was != nil && Same(was.is, is):
		return to, false, err
	case !known:
		o.last.Store(nil)
		to.Gone = true
		return to, true, err
	}
	to.Is = is
	o.last.Store(&putOut[V]{is, to.At})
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

type Compares[V any] interface{ Same(as V) bool }

func Same[V any](a, b V) bool {
	if own, compares := any(a).(Compares[V]); compares {
		return own.Same(b)
	}
	return reflect.DeepEqual(a, b)
}
