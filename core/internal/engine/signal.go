package engine

import (
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type answer[A any] interface{ same(as A) bool }

type signalOf[A answer[A]] string

func (s signalOf[A]) changes() fromSignal { return fromSignal{Stream: string(s)} }

type signal[A answer[A]] struct {
	name   signalOf[A]
	latest atomic.Pointer[A]
	says   func(stream string, ev occurrence.Observed)
}

type newAnswer[A any] struct{ was, is A }

const theAnswer = "answer"

func (s *signal[A]) answer() (latest A) {
	if is := s.latest.Load(); is != nil {
		latest = *is
	}
	return latest
}

func (s *signal[A]) puts(is A) {
	was := s.answer()
	if is.same(was) {
		return
	}
	s.latest.Store(&is)
	if now := time.Now(); s.says != nil {
		s.says(string(s.name), occurrence.Observed{ID: now.Format(time.RFC3339Nano), At: now, Stream: string(s.name), Data: map[string]any{theAnswer: newAnswer[A]{was, is}}})
	}
}

func answersIn[A any](d dispatch.Due) []newAnswer[A] {
	var out []newAnswer[A]
	for _, ev := range d.Occurrence.Observed() {
		if a, ok := ev.Data[theAnswer].(newAnswer[A]); ok {
			out = append(out, a)
		}
	}
	return out
}
