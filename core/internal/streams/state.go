package streams

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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
	var former struct {
		Streams map[string]*StreamState `json:"watchers"`
	}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(st.Streams) == 0 && json.Unmarshal(b, &former) == nil && former.Streams != nil {
		st.Streams = former.Streams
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
	return atomicfile.WriteJSON(path, struct {
		*State
		Former map[string]*StreamState `json:"watchers"`
	}{st, st.Streams})
}

func (st *State) Of(name string) *StreamState {
	w := st.Streams[name]
	if w == nil {
		w = &StreamState{}
		st.Streams[name] = w
	}
	return w
}

func (w *StreamState) New(events []occurrence.Observed, now time.Time) []occurrence.Observed {
	if w.Seen == nil {
		w.Seen = map[string]time.Time{}
	}
	var fresh []occurrence.Observed
	for _, e := range events {
		if _, ok := w.Seen[e.ID]; ok {
			continue
		}
		w.Seen[e.ID] = now
		fresh = append(fresh, e)
	}
	if len(fresh) > 0 {
		at := now
		w.LastEventAt = &at
	}
	for id, at := range w.Seen {
		if now.Sub(at) > SeenFor {
			delete(w.Seen, id)
		}
	}
	if over := len(w.Seen) - MaxSeen; over > 0 {
		ids := make([]string, 0, len(w.Seen))
		for id := range w.Seen {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return w.Seen[ids[i]].Before(w.Seen[ids[j]]) })
		for _, id := range ids[:over] {
			delete(w.Seen, id)
		}
	}
	return fresh
}

func (w *StreamState) Failed(err error, now time.Time) {
	at := now
	w.Error, w.ErrorAt = err.Error(), &at
}

func (w *StreamState) Worked() { w.Error, w.ErrorAt = "", nil }
