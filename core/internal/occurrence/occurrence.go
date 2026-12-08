// Package occurrence is when routines and hooks happen: an occurrence is one
// time one is due to run, from its schedule (past or future), a backfill, a
// hand or an event. Runs carry one through the scheduler and the
// dispatcher, run execution, run status and history. A routine's are
// computed here, in memory, from what it is (Routine); nothing here reads
// history or knows about runs.
package occurrence

import "time"

// Key identifies a routine's occurrence at t whatever fired it: its time,
// in RFC 3339 and UTC, so it's the same key whatever the time zone.
func Key(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// EventKey identifies a hook's occurrence: the event, <watcher>:<event ID>.
func EventKey(watcher, id string) string { return watcher + ":" + id }

// Trigger kinds.
const (
	// Schedule is a routine's occurrence on its schedule, fired by the
	// scheduler.
	Schedule = "schedule"
	// Manual is `autono run` (or a frontend's "run now").
	Manual = "manual"
	// Backfill is a routine's occurrence I made at a past time (a
	// backfill), and its run.
	Backfill = "backfill"
	// CatchUp is a run catching up a gap of a routine (as of its time) or a
	// hook (with its event).
	CatchUp = "catch-up"
	// Event is a hook's run for an event a watcher printed (a hook fired by
	// hand with a sample event is Manual).
	Event = "event"
)

// Occurrence is one time a routine or a hook is due to run, and what
// fired it.
type Occurrence struct {
	// Trigger is what fired it (Schedule, Manual, Backfill, CatchUp,
	// Event).
	Trigger string `json:"trigger"`
	// ID is unique per routine and trigger, e.g. "schedule:2026-11-19T09:20:00".
	ID string `json:"id"`
	// At is the time the run is for: its time on the schedule, the start of
	// a manual run, or the occurrence a catch-up runs. A routine's today/since/now come from it.
	At time.Time `json:"at"`
	// Data is what the trigger carries: a hook's events, under "events".
	Data map[string]any `json:"data,omitempty"`
}

// New is an occurrence of kind at t, identified by kind and time.
func New(kind string, t time.Time) Occurrence {
	return Occurrence{Trigger: kind, ID: kind + ":" + t.Format("2006-01-02T15:04:05"), At: t}
}

// CatchesUp says whether it's a catch-up's run (of a gap, or of an
// occurrence backfilled): never a routine's last run.
func (o Occurrence) CatchesUp() bool { return o.Trigger == CatchUp || o.Trigger == Backfill }

// Stale is how late something that happened at at is by now, and whether
// that is past staleness (too late to start).
func Stale(at, now time.Time, staleness time.Duration) (time.Duration, bool) {
	late := now.Sub(at)
	return late, late > staleness
}

// Input is the occurrence as the routine's `trigger` input.
func (o Occurrence) Input() map[string]any {
	in := map[string]any{"kind": o.Trigger, "id": o.ID, "at": o.At.Format(time.RFC3339)}
	if len(o.Data) > 0 {
		in["data"] = o.Data
	}
	return in
}
