package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Mutation interface {
	apply(g *graph) error
}

type nodesChange interface {
	changed(g *graph) []statustree.Node
}

type reading interface {
	nodesChange
	unchanged(g *graph) bool
}

type record interface {
	Mutation
	bookkeeping() bool
}

type changing func(g *graph) error

func (c changing) apply(g *graph) error { return c(g) }

type Directness int

const (
	None Directness = iota
	Indirect
	Direct
)

type In struct{ Outside, State, Status bool }

type Out struct{ Outside, Memory Directness }

type Flow struct {
	In  In
	Out Out
}

type Changes struct {
	Mutations     []Mutation
	Notifications []Notification
}

type Notification struct {
	notifications.Notification
	Problem, Recovered string
	Log                bool
}

func logged(line string) Notification {
	return Notification{Notification: notifications.Notification{Title: line}, Log: true}
}

func (c Changes) empty() bool { return len(c.Mutations) == 0 && len(c.Notifications) == 0 }

type Action func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error

var errBrokeItsFlow = errors.New("broke its kind's flow")

func (f *Flow) allows(c Changes) error {
	switch {
	case len(c.Mutations) > 0 && (f == nil || f.Out.Memory != Direct):
		return fmt.Errorf("%w: it may not change memory", errBrokeItsFlow)
	case len(c.Notifications) > 0 && f != nil && f.Out.Memory != Indirect:
		return fmt.Errorf("%w: it may not tell", errBrokeItsFlow)
	}
	return nil
}

type found[T any] struct {
	node  statustree.Node
	field *atomic.Pointer[T]
	value *T
}

func foundOn[T any](n statustree.Node, field *atomic.Pointer[T], v T) *found[T] {
	return &found[T]{node: n, field: field, value: &v}
}

func (f *found[T]) unchanged(*graph) bool {
	was := f.field.Load()
	return was != nil && reflect.DeepEqual(*was, *f.value)
}

func (f *found[T]) apply(*graph) error {
	f.field.Store(f.value)
	return nil
}

func (f *found[T]) changed(*graph) []statustree.Node { return []statustree.Node{f.node} }

func byHand(d dispatch.Due) bool { return d.Occurrence.Origin() == occurrence.Manual }

type stamped[T comparable] struct {
	Value T
	For   string
	At    time.Time
}

func (s *stamped[T]) due(now time.Time, period time.Duration, readFor string) bool {
	return s == nil || s.For != readFor || now.Sub(s.At) >= period
}

type restamped[T comparable] struct {
	node  statustree.Node
	field *atomic.Pointer[stamped[T]]
	value *stamped[T]
}

func stampedOn[T comparable](n statustree.Node, field *atomic.Pointer[stamped[T]], v T, readFor string, at time.Time) *restamped[T] {
	return &restamped[T]{node: n, field: field, value: &stamped[T]{Value: v, For: readFor, At: at}}
}

func (r *restamped[T]) unchanged(*graph) bool {
	was := r.field.Load()
	return was != nil && was.Value == r.value.Value
}

func (r *restamped[T]) apply(*graph) error {
	r.field.Store(r.value)
	return nil
}

func (r *restamped[T]) changed(*graph) []statustree.Node { return []statustree.Node{r.node} }
