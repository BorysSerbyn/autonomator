package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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
	taken []statustree.Node
	shown bool

	answered bool
}

func changed(nodes ...statustree.Node) effect { return effect{nodes: nodes, shown: true} }

func bookkeeping(nodes ...statustree.Node) effect { return effect{nodes: nodes} }

func (e effect) and(o effect) effect {
	return effect{nodes: append(e.nodes, o.nodes...), taken: append(e.taken, o.taken...), shown: e.shown || o.shown, answered: e.answered || o.answered}
}

const answers = "what should exist"

func fileOf(n statustree.Node) string { return "the file of " + n.Key() }

func (e effect) keys() []string {
	keys := make([]string, 0, len(e.nodes)+len(e.taken))
	for _, n := range e.nodes {
		keys = append(keys, n.Key())
	}
	for _, n := range e.taken {
		keys = append(keys, fileOf(n))
	}
	if e.answered {
		keys = append(keys, answers)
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
