package streams

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type State struct {
	Version int                     `json:"version"`
	Streams map[string]*StreamState `json:"streams"`
}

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

const stateVersion = 1

func LoadState(path string) (*State, error) {
	st := &State{Version: stateVersion, Streams: map[string]*StreamState{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if st.Version != stateVersion {
		return nil, fmt.Errorf("%s: unknown state version %d", path, st.Version)
	}
	if st.Streams == nil {
		st.Streams = map[string]*StreamState{}
	}
	return st, nil
}

func (st *State) Save(path string) error {
	return atomicfile.WriteJSON(path, st)
}

func (st *State) Of(name string) *StreamState {
	state := st.Streams[name]
	if state == nil {
		state = &StreamState{}
		st.Streams[name] = state
	}
	return state
}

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
	if len(fresh) > 0 {
		at := now
		s.LastEventAt = &at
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

func (s *StreamState) Failed(err error, now time.Time) {
	at := now
	s.Error, s.ErrorSays, s.ErrorAt = words.Clip(said.TextOf(err).String(), words.LineCap), said.Text{}, &at
}

func (s *StreamState) Worked() { s.Error, s.ErrorSays, s.ErrorAt = "", said.Text{}, nil }

func (s *StreamState) Failing() said.Text {
	if s.Error != "" {
		return said.T(s.Error)
	}
	return s.ErrorSays
}
