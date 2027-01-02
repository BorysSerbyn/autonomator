package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
)

const theAppsKey = "core"

type archived interface{ Tells(says func()) }

func (g *graph) movesWith(kept archived, of thing, streams ...string) {
	kept.Tells(func() { g.state.Changed(of.Key(), streams...) })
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

func (s *stamped[T]) readOf(this string) (is T) {
	if s != nil && s.For == this {
		is = s.Value
	}
	return is
}

func (s stamped[T]) Same(as stamped[T]) bool {
	return s.For == as.For && evaluating.Same(s.Value, as.Value)
}
