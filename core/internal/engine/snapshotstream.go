package engine

import (
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type compares[A any] interface{ same(as A) bool }

type snapshotsOf[A compares[A]] string

func (s snapshotsOf[A]) changes() fromSnapshot { return fromSnapshot{Stream: string(s)} }

type snapshotStream[A compares[A]] struct {
	name   snapshotsOf[A]
	latest atomic.Pointer[A]
	says   func(stream string, ev occurrence.Observed)
}

type newSnapshot[A any] struct{ was, is A }

const theSnapshot = "snapshot"

func (s *snapshotStream[A]) last() (latest A) {
	if is := s.latest.Load(); is != nil {
		latest = *is
	}
	return latest
}

func (s *snapshotStream[A]) puts(is A) {
	was := s.last()
	if is.same(was) {
		return
	}
	s.latest.Store(&is)
	if now := time.Now(); s.says != nil {
		s.says(string(s.name), occurrence.Observed{ID: now.Format(time.RFC3339Nano), At: now, Stream: string(s.name), Data: map[string]any{theSnapshot: newSnapshot[A]{was, is}}})
	}
}

func snapshotsIn[A any](d dispatch.Due) []newSnapshot[A] {
	var out []newSnapshot[A]
	for _, ev := range d.Occurrence.Observed() {
		if a, ok := ev.Data[theSnapshot].(newSnapshot[A]); ok {
			out = append(out, a)
		}
	}
	return out
}
