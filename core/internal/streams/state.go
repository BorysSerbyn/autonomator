package streams

import (
	"cmp"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type StreamState struct {
	LastPollAt *time.Time
	TriedAt    time.Time
	StartedAt  *time.Time
	Cursor     *string
	Failing    *Failure
	IsRead     bool
}

type Failure struct {
	Error string
	Since time.Time
}

func (f *Failure) orNow(why string, at time.Time) *Failure {
	if f == nil {
		return &Failure{why, at}
	}
	return &Failure{why, f.Since}
}

type Read struct {
	At      time.Time
	Started bool
	Cursor  *string
	Polled  bool
	Worked  bool
	Failed  said.Text
	Events  []occurrence.Observed
}

func (s StreamState) PolledAt(afresh bool) time.Time {
	if afresh {
		return *cmp.Or(s.LastPollAt, &time.Time{})
	}
	return s.TriedAt
}

func (s StreamState) ReadsFrom(log ReadOnlyLog) string {
	if s.Cursor != nil {
		return *s.Cursor
	}
	return log.Cursor()
}

func (r Read) To(s *StreamState, log Log) (fresh []occurrence.Observed, err error) {
	at := r.At
	s.IsRead = s.IsRead || !r.Started
	if r.Polled {
		s.TriedAt = at
	}
	switch {
	case !r.Failed.IsZero():
		s.Failing = s.Failing.orNow(words.Clip(r.Failed.String(), words.LineCap), at)
		return nil, nil
	case r.Started:
		s.StartedAt = &at
		return nil, nil
	case r.Polled:
		s.LastPollAt = &at
	}
	cursor := s.ReadsFrom(log)
	if r.Cursor != nil {
		cursor = *r.Cursor
	}
	fresh, err = log.New(r.Events, cursor, at)
	if s.Cursor = &cursor; r.Worked || len(fresh) > 0 && !r.Polled {
		s.Failing = nil
	}
	return fresh, err
}
