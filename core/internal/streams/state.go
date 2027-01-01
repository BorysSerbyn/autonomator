package streams

import (
	"cmp"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type StreamState struct {
	LastPollAt *time.Time
	TriedAt    time.Time
	StartedAt  *time.Time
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

func (r Read) To(s *StreamState, log Log, whoTakes WhoTakes) (fresh []occurrence.Observed, err error) {
	at := r.At
	if r.Polled {
		s.TriedAt = at
	}
	switch {
	case !r.Failed.IsZero():
		return nil, log.Failed(words.Clip(r.Failed.String(), words.LineCap), at)
	case r.Started:
		s.StartedAt = &at
	}
	if r.Polled {
		s.LastPollAt = &at
	}
	cursor := log.Cursor()
	if r.Cursor != nil {
		cursor = *r.Cursor
	}
	fresh, err = log.New(r.Events, cursor, at, whoTakes)
	if r.Worked || len(fresh) > 0 && !r.Polled {
		err = errors.Join(err, log.Worked(at))
	}
	return fresh, err
}
