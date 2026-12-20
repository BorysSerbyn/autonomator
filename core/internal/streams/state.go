package streams

import (
	"sort"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type StreamState struct {
	Cursor      string               `json:"cursor,omitempty"`
	Seen        map[string]time.Time `json:"seen,omitempty"`
	LastPollAt  *time.Time           `json:"lastPollAt,omitempty"`
	StartedAt   *time.Time           `json:"startedAt,omitempty"`
	LastEventAt *time.Time           `json:"lastEventAt,omitempty"`
	Error       string               `json:"error,omitempty"`
	ErrorSays   said.Text            `json:"errorSays,omitzero"`
	ErrorAt     *time.Time           `json:"errorAt,omitempty"`
}

const (
	SeenFor = 7 * 24 * time.Hour
	MaxSeen = 5000
)

func (s *StreamState) New(events []occurrence.Observed, now time.Time) []occurrence.Observed {
	if s.Seen == nil {
		s.Seen = map[string]time.Time{}
	}
	var fresh []occurrence.Observed
	for _, e := range events {
		if _, ok := s.Seen[e.ID]; ok {
			continue
		}
		s.Seen[e.ID] = now
		fresh = append(fresh, e)
	}
	for id, at := range s.Seen {
		if now.Sub(at) > SeenFor {
			delete(s.Seen, id)
		}
	}
	if over := len(s.Seen) - MaxSeen; over > 0 {
		ids := make([]string, 0, len(s.Seen))
		for id := range s.Seen {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return s.Seen[ids[i]].Before(s.Seen[ids[j]]) })
		for _, id := range ids[:over] {
			delete(s.Seen, id)
		}
	}
	return fresh
}

type Read struct {
	At           time.Time
	Started      bool
	Cursor       *string
	Polled       bool
	Worked       bool
	Failed       said.Text
	Events       []occurrence.Observed
	NeverRepeats bool
}

func (r Read) To(s *StreamState) (fresh []occurrence.Observed) {
	at := r.At
	switch {
	case !r.Failed.IsZero():
		s.Error, s.ErrorSays, s.ErrorAt = words.Clip(r.Failed.String(), words.LineCap), said.Text{}, &at
		return nil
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
	fresh = r.Events
	if r.NeverRepeats {
		s.Seen = nil
	} else {
		fresh = s.New(r.Events, at)
	}
	if len(fresh) > 0 {
		s.LastEventAt = &at
		if !r.Polled {
			s.Worked()
		}
	}
	return fresh
}

func (s *StreamState) Worked() { s.Error, s.ErrorSays, s.ErrorAt = "", said.Text{}, nil }

func (s StreamState) Failing() said.Text {
	if s.Error != "" {
		return said.T(s.Error)
	}
	return s.ErrorSays
}
