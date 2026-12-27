package engine

import (
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type snapshotsOf[A compares[A]] string

func (s snapshotsOf[A]) changes() fromSnapshot { return fromSnapshot{stream: string(s)} }

type snapshotStream[A compares[A]] struct {
	name   snapshotsOf[A]
	latest atomic.Pointer[A]
	says   func(is occurrence.Observed)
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
	if s.says != nil {
		s.says(s.taken(was, time.Now()))
	}
}

func (s *snapshotStream[A]) taken(was A, now time.Time) occurrence.Observed {
	is := s.latest.Load()
	if is == nil {
		return occurrence.Observed{}
	}
	return occurrence.Observed{ID: now.Format(time.RFC3339Nano), At: now, Stream: string(s.name), Data: map[string]any{theSnapshot: newSnapshot[A]{was, *is}}}
}

func snapshotsIn[A any](j dispatch.Job) []newSnapshot[A] {
	var out []newSnapshot[A]
	for _, ev := range j.Why.Observed() {
		if a, ok := ev.Data[theSnapshot].(newSnapshot[A]); ok {
			out = append(out, a)
		}
	}
	return out
}
