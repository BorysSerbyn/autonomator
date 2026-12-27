package engine

import (
	"reflect"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Mutation interface {
	apply(g *graph) error
}

var aNewHour = changeTo(&clockStream{})

type Notification struct{ reporters.Notice }

func byHand(j dispatch.Job) bool { return j.Why.Origin() == occurrence.Manual }

type stamped[T any] struct {
	Value T
	For   string
	At    time.Time
}

func (s *stamped[T]) due(now time.Time, period time.Duration, readFor string) bool {
	return s == nil || s.For != readFor || now.Sub(s.At) >= period
}

func (s stamped[T]) same(as stamped[T]) bool { return same(s.Value, as.Value) }

func same(a, b any) bool { return reflect.DeepEqual(a, b) }
