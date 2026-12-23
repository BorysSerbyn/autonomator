package streams

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type StreamState struct {
	AcrossRestarts
	LastPollAt *time.Time
	StartedAt  *time.Time
	ErrorAt    *time.Time
}

type AcrossRestarts struct {
	Cursor      string     `json:"cursor,omitempty"`
	LastEventAt *time.Time `json:"lastEventAt,omitempty"`
	Error       string     `json:"error,omitempty"`
	ErrorSays   said.Text  `json:"errorSays,omitzero"`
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
		s.Error, s.ErrorSays, s.ErrorAt = words.Clip(r.Failed.String(), words.LineCap), said.Text{}, &at
		return nil, nil
	case r.Started:
		s.StartedAt = &at
	}
	if r.Cursor != nil {
		s.Cursor = *r.Cursor
	}
	if r.Polled {
		s.LastPollAt = &at
	}
	if r.Worked {
		s.Worked()
	}
	fresh, err = seen.New(r.Events, at)
	if len(fresh) > 0 && !r.Polled {
		s.Worked()
	}
	return fresh, err
}

func (s *StreamState) Worked() { s.Error, s.ErrorSays, s.ErrorAt = "", said.Text{}, nil }

func (s AcrossRestarts) Failing() said.Text {
	if s.Error != "" {
		return said.T(s.Error)
	}
	return s.ErrorSays
}
