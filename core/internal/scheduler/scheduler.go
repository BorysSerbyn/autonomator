package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Job struct {
	Name        string
	Schedule    string
	Staleness   time.Duration
	Enabled     bool
	Parallel    bool
	Window      time.Duration
	StandsAlone bool
}

type Scheduler struct {
	StatePath  string
	Jobs       func() ([]Job, error)
	Dispatcher *dispatch.Dispatcher
	Now        func() time.Time
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scheduler) Tick(ctx context.Context) error {
	jobs, err := s.Jobs()
	if err != nil {
		return err
	}

	state, err := s.load()
	if err != nil {
		return err
	}
	now := s.now()
	var run []dispatch.Due
	for _, j := range jobs {
		state.on(j, now)
		if j.Schedule == "" {
			continue
		}
		if !j.Enabled {
			state.setTime(j.Name, occurrence.Schedule, now)
			continue
		}
		if s.Dispatcher.Busy(j.Name) {
			continue
		}
		if occurrence.Valid(j.Schedule) != nil {
			continue
		}
		last, seen := state.time(j.Name, occurrence.Schedule)
		if !seen {
			last = now.Add(-j.Staleness)
			state.setTime(j.Name, occurrence.Schedule, last)
		}
		for occ := range (occurrence.Routine{Schedule: j.Schedule, Since: last}).Past(now) {
			state.setTime(j.Name, occurrence.Schedule, occ.At)
			due := dispatch.Due{Target: j.Name, Occurrence: occ, Staleness: j.Staleness, Parallel: j.Parallel}
			if late, stale := occurrence.Stale(occ.At, now, j.Staleness); stale {
				s.Dispatcher.Missed(due, late)
			} else {
				run = append(run, due)
			}
			break
		}
	}
	if err := s.save(state); err != nil {
		return err
	}
	sort.SliceStable(run, func(a, b int) bool {
		if run[a].Staleness != run[b].Staleness {
			return run[a].Staleness < run[b].Staleness
		}
		return run[a].Target < run[b].Target
	})
	s.Dispatcher.SubmitAll(ctx, run)
	return nil
}

type state struct {
	Version  int                            `json:"version"`
	Routines map[string]map[string]string   `json:"routines"`
	On       map[string]*occurrence.Routine `json:"on,omitempty"`
}

func (st *state) on(j Job, now time.Time) {
	o := st.On[j.Name]
	if o == nil || o.Schedule != j.Schedule || !j.StandsAlone {
		delete(st.On, j.Name)
		if j.Enabled && j.StandsAlone {
			st.On[j.Name] = &occurrence.Routine{Schedule: j.Schedule, Since: now.Add(-time.Nanosecond)}
		}
		return
	}
	open := len(o.Off) > 0 && o.Off[len(o.Off)-1].To.IsZero()
	switch {
	case !j.Enabled && !open:
		o.Off = append(o.Off, occurrence.Span{From: now})
	case j.Enabled && open:
		o.Off[len(o.Off)-1].To = now
	}
	from := now.Add(-j.Window)
	o.Off = slices.DeleteFunc(o.Off, func(sp occurrence.Span) bool { return !sp.To.IsZero() && sp.To.Before(from) })
}

func LoadOn(path, name string) (occurrence.Routine, bool, error) {
	st, err := (&Scheduler{StatePath: path}).load()
	if err != nil || st.On[name] == nil {
		return occurrence.Routine{}, false, err
	}
	return *st.On[name], true, nil
}

const stateVersion = 2

func (st *state) time(name, kind string) (time.Time, bool) {
	v, ok := st.Routines[name][kind]
	if !ok {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	return t, err == nil
}

func (st *state) setTime(name, kind string, t time.Time) {
	if st.Routines[name] == nil {
		st.Routines[name] = map[string]string{}
	}
	st.Routines[name][kind] = t.Format(time.RFC3339Nano)
}

func (s *Scheduler) load() (*state, error) {
	st := &state{Version: stateVersion, Routines: map[string]map[string]string{}, On: map[string]*occurrence.Routine{}}
	b, err := os.ReadFile(s.StatePath)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, fmt.Errorf("%s: %w", s.StatePath, err)
	}
	if st.Version != stateVersion {
		return nil, fmt.Errorf("%s: unknown state version %d", s.StatePath, st.Version)
	}
	if st.Routines == nil {
		st.Routines = map[string]map[string]string{}
	}
	if st.On == nil {
		st.On = map[string]*occurrence.Routine{}
	}
	return st, nil
}

func (s *Scheduler) save(st *state) error { return atomicfile.WriteJSON(s.StatePath, st) }
