// Package scheduler is the clock's side of the dispatcher: it decides when
// routines are due. It knows staleness, what already ran and when each
// routine was on, takes their occurrences from the occurrence package, and
// hands what's due to a dispatch.Dispatcher, which runs them (or records
// them missed). The daemon drives it with a periodic Tick.
//
// Semantics:
//   - Each routine's most recent occurrence that hasn't been handled is due.
//   - One older than the routine's staleness is recorded as missed, not run
//     (e.g. the Mac was asleep through the standup); the earlier ones aren't
//     recorded: they're known from when it was on (On).
//   - Occurrences are marked handled before they're handed on: a crash never
//     re-runs a routine that may already have posted (at most once).
//   - What's due in one tick is handed over together, tightest staleness
//     first, so a standup isn't held up behind a digest (the dispatcher
//     takes it from there: queued routines one at a time, staleness checked
//     again just before each run, parallel ones at once). Ticks never wait
//     for runs.
//   - A routine never overlaps itself: while its run (queued or running) is
//     going, its next occurrence isn't handled, so it waits, and is missed
//     once it's past its staleness.
//   - With no history (first start), only an occurrence within its staleness
//     runs.
//   - Disabled routines don't run and don't build up a backlog.
//
// What was handled is kept per routine and per trigger, so triggers other
// than its schedule can be added.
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

// Job is one routine as the scheduler sees it, or a hook (no schedule),
// for when it's been on.
type Job struct {
	Name      string
	Schedule  string // 5-field cron, local time; empty = by hand only
	Staleness time.Duration
	Enabled   bool
	// Parallel runs alongside other runs instead of in the queue.
	Parallel bool
	// Window is how long the spans it was off are kept (On).
	Window time.Duration
	// StandsAlone keeps its On: its runs stand alone, so its occurrences
	// can be gaps.
	StandsAlone bool
}

// Scheduler hands due jobs to Dispatcher. All fields but Now are
// required.
type Scheduler struct {
	// StatePath stores what was handled, per routine and trigger.
	StatePath string
	// Jobs is called on every tick, so config and routine files reload live.
	// Jobs must only return valid schedules; invalid ones are skipped.
	Jobs func() ([]Job, error)
	// Dispatcher runs what's due (each job's Due: its name, occurrence,
	// staleness and whether it's parallel), and records what's missed
	// (Missed: one too late to run at all).
	Dispatcher *dispatch.Dispatcher
	// Now is the clock (tests); nil means time.Now.
	Now func() time.Time
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Tick handles everything due now.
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
			continue // its occurrence waits for the run going on (or goes stale)
		}
		if occurrence.Valid(j.Schedule) != nil {
			continue
		}
		last, seen := state.time(j.Name, occurrence.Schedule)
		if !seen {
			last = now.Add(-j.Staleness) // first start: only catch up within staleness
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
		return err // don't run what we couldn't mark handled
	}
	// Tightest staleness first (then by name), so the ones that wait are
	// the looser ones.
	sort.SliceStable(run, func(a, b int) bool {
		if run[a].Staleness != run[b].Staleness {
			return run[a].Staleness < run[b].Staleness
		}
		return run[a].Target < run[b].Target
	})
	s.Dispatcher.SubmitAll(ctx, run)
	return nil
}

// state is what each routine has handled, per trigger: for its schedule, the
// last occurrence handled (RFC 3339); other triggers keep their own marker (e.g. an ID).
type state struct {
	Version  int                          `json:"version"`
	Routines map[string]map[string]string `json:"routines"`
	// On is, per routine with a schedule, when it has been on: what its
	// occurrences come from.
	On map[string]*occurrence.Routine `json:"on,omitempty"`
}

// on records j as it is at now in its On: started afresh (its occurrences
// from now on) when it's first turned on, its schedule changes or its runs
// come to stand alone; an off span opened or closed. One whose runs
// supersede has none.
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

// LoadOn is when the routine called name has been on, as the scheduler
// whose state is at path recorded it; false when it never was (with its
// schedule as it is).
func LoadOn(path, name string) (occurrence.Routine, bool, error) {
	st, err := (&Scheduler{StatePath: path}).load()
	if err != nil || st.On[name] == nil {
		return occurrence.Routine{}, false, err
	}
	return *st.On[name], true, nil
}

// stateVersion is the state file's format: 2 keeps a marker per trigger
// (version 1, one time per routine, isn't read).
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
