package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Mutation interface {
	apply(g *graph) (effect, error)
}

type effect struct {
	nodes []statustree.Node
	parts []string
	shown bool
}

func changed(nodes ...statustree.Node) effect { return effect{nodes: nodes, shown: true} }

func bookkeeping(nodes ...statustree.Node) effect { return effect{nodes: nodes} }

func fileOf(n statustree.Node) string { return "the file of " + n.Key() }

func definitionOf(n statustree.Node) string { return "the definition of " + n.Key() }

func fileNoticed(n statustree.Node) effect { return effect{parts: []string{fileOf(n)}} }

func redefined(nodes ...statustree.Node) effect {
	did := changed(nodes...)
	for _, n := range nodes {
		did.parts = append(did.parts, definitionOf(n))
	}
	return did
}

func (e effect) and(o effect) effect {
	return effect{nodes: append(e.nodes, o.nodes...), parts: append(e.parts, o.parts...), shown: e.shown || o.shown}
}

func (e effect) moved() []string {
	keys := slices.Clone(e.parts)
	for _, n := range e.nodes {
		keys = append(keys, n.Key())
	}
	return keys
}

type Directness int

const (
	None Directness = iota
	Indirect
	Direct
)

type In struct{ Outside, State, Status bool }

type Out struct{ Outside, State Directness }

type Flow struct {
	In  In
	Out Out
}

type Changes struct {
	Mutations     []Mutation
	Notifications []Notification
}

type Notification struct {
	reporters.Notice
	Log bool
}

func logged(line string) Notification {
	return Notification{Notice: reporters.Notice{Notification: notifications.Notification{Title: line}}, Log: true}
}

func (c Changes) empty() bool { return len(c.Mutations) == 0 && len(c.Notifications) == 0 }

type Action func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error

var errBrokeItsFlow = errors.New("broke its kind's flow")

func (f *Flow) allows(c Changes) error {
	switch {
	case len(c.Mutations) > 0 && (f == nil || f.Out.State != Direct):
		return fmt.Errorf("%w: it may not change the state", errBrokeItsFlow)
	case len(c.Notifications) > 0 && f != nil && f.Out.State != Indirect:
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

func (f *found[T]) apply(*graph) (effect, error) {
	if was := f.field.Swap(f.value); was != nil && reflect.DeepEqual(*was, *f.value) {
		return effect{}, nil
	}
	return changed(f.node), nil
}

func byHand(d dispatch.Due) bool { return d.Occurrence.Origin() == occurrence.Manual }

type stamped[T any] struct {
	Value T
	For   string
	At    time.Time
}

func (s *stamped[T]) due(now time.Time, period time.Duration, readFor string) bool {
	return s == nil || s.For != readFor || now.Sub(s.At) >= period
}

type restamped[T any] struct {
	node  statustree.Node
	field *atomic.Pointer[stamped[T]]
	value *stamped[T]
}

func stampedOn[T any](n statustree.Node, field *atomic.Pointer[stamped[T]], v T, readFor string, at time.Time) *restamped[T] {
	return &restamped[T]{node: n, field: field, value: &stamped[T]{Value: v, For: readFor, At: at}}
}

func (r *restamped[T]) apply(*graph) (effect, error) {
	if was := r.field.Swap(r.value); was != nil && reflect.DeepEqual(was.Value, r.value.Value) {
		return effect{}, nil
	}
	return changed(r.node), nil
}
