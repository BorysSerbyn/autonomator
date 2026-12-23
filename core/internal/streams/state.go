package streams

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type StreamState struct {
	Error      string
	ErrorAt    *time.Time
	LastPollAt *time.Time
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

func (r Read) To(s *StreamState, seen Seen) (fresh []occurrence.Observed, err error) {
	at := r.At
	switch {
	case !r.Failed.IsZero():
		s.Error, s.ErrorAt = words.Clip(r.Failed.String(), words.LineCap), &at
		return nil, nil
	case r.Started:
		s.StartedAt = &at
	}
	if r.Polled {
		s.LastPollAt = &at
	}
	fresh, err = seen.New(r.Events, at)
	if r.Cursor != nil {
		err = errors.Join(err, seen.MoveTo(*r.Cursor, at))
	}
	if r.Worked || len(fresh) > 0 && !r.Polled {
		s.Worked()
	}
	return fresh, err
}

func (s *StreamState) Worked() { s.Error, s.ErrorAt = "", nil }
