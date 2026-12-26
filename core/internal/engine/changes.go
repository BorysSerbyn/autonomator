package engine

import (
	"reflect"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Mutation interface {
	apply(g *graph) (effect, error)
}

type effect struct {
	nodes  []statustree.Node
	events []string
	shown  bool
}

func changed(nodes ...statustree.Node) effect { return effect{nodes: nodes, shown: true} }

func bookkeeping(nodes ...statustree.Node) effect { return effect{nodes: nodes} }

func (e effect) and(o effect) effect {
	return effect{nodes: append(e.nodes, o.nodes...), events: append(e.events, o.events...), shown: e.shown || o.shown}
}

const (
	answers = "what should exist"
	theHour = "the hour"
)

var (
	anAnswer = fromStateChange{Stream: stateChanges, Event: answers}
	aNewHour = fromStateChange{Stream: stateChanges, Event: theHour, of: (&clockStream{}).Key()}
)

type Notification struct{ reporters.Notice }

func holds[V any](field *atomic.Pointer[V], v V) (moved bool) {
	was := field.Swap(&v)
	return was == nil || !reflect.DeepEqual(*was, v)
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

func restamps[V any](field *atomic.Pointer[stamped[V]], v V, readFor string, at time.Time) (moved bool) {
	was := field.Swap(&stamped[V]{Value: v, For: readFor, At: at})
	return was == nil || !reflect.DeepEqual(was.Value, v)
}

func same(a, b any) bool { return reflect.DeepEqual(a, b) }
