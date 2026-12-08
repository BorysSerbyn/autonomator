// Package scheduler decides when routines run. It is pure policy: it knows
// staleness, what already ran and when each routine was on, takes their
// occurrences from the occurrence package, and calls back to run a routine
// or record a missed one. The daemon drives it with a periodic Tick.
//
// Semantics:
//   - Each routine's most recent occurrence that hasn't been handled is due.
//   - One older than the routine's staleness is recorded as missed, not run
//     (e.g. the Mac was asleep through the standup); the earlier ones aren't
//     recorded: they're known from when it was on (On).
//   - Occurrences are marked handled before running: a crash never re-runs
//     a routine that may already have posted (at most once).
//   - Queued routines (the default) run one at a time, tightest staleness
//     first, so a standup isn't held up behind a digest; staleness is
//     re-checked just before each run. Parallel routines start right away,
//     alongside the queue and each other. Ticks never wait for runs.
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
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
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

// Scheduler runs due jobs. All callbacks are required.
type Scheduler struct {
	// StatePath stores what was handled, per routine and trigger.
	StatePath string
	// Jobs is called on every tick, so config and routine files reload live.
	// Jobs must only return valid schedules; invalid ones are skipped.
	Jobs func() ([]Job, error)
	// Run runs one routine for an occurrence (and records its outcome). The
	// job carries its staleness: a run that has to wait (for runs elsewhere)
	// re-checks it before it starts. queuedAt is when it started waiting in
	// the queue, nil when it didn't.
	Run func(ctx context.Context, j Job, o occurrence.Occurrence, queuedAt *time.Time)
	// Missed records an occurrence that was too late to run.
	Missed func(name string, o occurrence.Occurrence, late time.Duration)
	// Queued, if set, records an occurrence waiting in the queue behind
	// another run since at. Called outside the scheduler's lock.
	Queued func(name string, o occurrence.Occurrence, at time.Time)
	// Now is the clock (tests); nil means time.Now.
	Now func() time.Time

	mu      sync.Mutex
	busy    map[string]bool // routines with a run from this scheduler, waiting or running
	queue   []due           // queued routines waiting for the worker
	working bool            // the queue worker is running
	runs    sync.WaitGroup  // runs (and the worker) in progress
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

type due struct {
	job    Job
	occ    occurrence.Occurrence
	queued *time.Time // when it started waiting in the queue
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
	var run []due
	for _, j := range jobs {
		state.on(j, now)
		if j.Schedule == "" {
			continue
		}
		if !j.Enabled {
			state.setTime(j.Name, occurrence.Schedule, now)
			continue
		}
		if s.isBusy(j.Name) {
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
			if late, stale := occurrence.Stale(occ.At, now, j.Staleness); stale {
				s.Missed(j.Name, occ, late)
			} else {
				run = append(run, due{job: j, occ: occ})
			}
			break
		}
	}
	if err := s.save(state); err != nil {
		return err // don't run what we couldn't mark handled
	}

	sortByStaleness(run) // so Queued names the ones that wait
	var waiting []due
	s.mu.Lock()
	if s.busy == nil {
		s.busy = map[string]bool{}
	}
	for _, d := range run {
		s.busy[d.job.Name] = true
		if d.job.Parallel {
			s.runs.Add(1)
			go func() {
				defer s.runs.Done()
				defer s.done(d.job.Name)
				s.Run(ctx, d.job, d.occ, nil)
			}()
			continue
		}
		if s.working || len(s.queue) > 0 {
			at := now
			d.queued = &at
			waiting = append(waiting, d)
		}
		s.queue = append(s.queue, d)
	}
	if len(s.queue) > 0 && !s.working {
		s.working = true
		s.runs.Add(1)
		go s.work(ctx)
	}
	s.mu.Unlock()
	if s.Queued != nil {
		for _, d := range waiting {
			s.Queued(d.job.Name, d.occ, *d.queued)
		}
	}
	return nil
}

// sortByStaleness orders runs tightest staleness first (then by name).
func sortByStaleness(ds []due) {
	sort.SliceStable(ds, func(a, b int) bool {
		if ds[a].job.Staleness != ds[b].job.Staleness {
			return ds[a].job.Staleness < ds[b].job.Staleness
		}
		return ds[a].job.Name < ds[b].job.Name
	})
}

// work runs queued routines one at a time, tightest staleness first, until
// the queue is empty. After shutdown (ctx done) it still hands each one to
// Run, which records that it didn't run.
func (s *Scheduler) work(ctx context.Context) {
	defer s.runs.Done()
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.working = false
			s.mu.Unlock()
			return
		}
		sortByStaleness(s.queue)
		d := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()
		if late, stale := occurrence.Stale(d.occ.At, s.now(), d.job.Staleness); stale {
			s.Missed(d.job.Name, d.occ, late)
		} else {
			s.Run(ctx, d.job, d.occ, d.queued)
		}
		s.done(d.job.Name)
	}
}

// Drop takes a routine out of the queue if it's still waiting there (not
// yet handed to Run), returning its occurrence and when it started waiting.
// It's how a waiting run is stopped.
func (s *Scheduler) Drop(name string) (occurrence.Occurrence, *time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.queue {
		if d.job.Name == name {
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			delete(s.busy, name)
			return d.occ, d.queued, true
		}
	}
	return occurrence.Occurrence{}, nil, false
}

func (s *Scheduler) isBusy(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy[name]
}

func (s *Scheduler) done(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, name)
}

// Wait waits for the runs this scheduler started. Call it after the last
// Tick (on shutdown).
func (s *Scheduler) Wait() { s.runs.Wait() }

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
