// Package runstatus defines the run-status record shared with frontends.
// The shape is the contract in contracts/run-status.schema.json; keep both in sync.
package runstatus

import (
	"fmt"
	"time"
)

// SchemaVersion is the contract version this package reads and writes.
const SchemaVersion = 2

// Health is the core's verdict; frontends show it as is. The app's is one
// of the four, by precedence (overall, in store.go): error, attention, ok, none. A
// routine's or a hook's own is attention only for gaps to catch up.
type Health string

// Health values.
const (
	HealthOK    Health = "ok"    // every routine is healthy
	HealthError Health = "error" // something's wrong (a routine, a hook, the scheduler, setup)
	// HealthAttention is nothing wrong, but something waits for me to see
	// to it: notifications to acknowledge, or gaps to catch up.
	HealthAttention Health = "attention"
	HealthNone      Health = "none" // no routines are set up
)

// SchedulerGrace is how long past an occurrence the scheduler may take to pick it up
// before the routine counts as unhealthy (the scheduler checks every 30s).
const SchedulerGrace = 2 * time.Minute

// StuckGrace is how long past its deadline a run may still be "running" before
// it counts as stuck (the run is cancelled at its deadline; this covers the
// time it takes to wind down and record its outcome).
const StuckGrace = 5 * time.Minute

// MaxRunDuration is the stuck limit for runs recorded without a deadline.
const MaxRunDuration = 25 * time.Minute

// Outcome of a routine run.
type Outcome string

// Outcome values.
const (
	OutcomeSuccess     Outcome = "success"
	OutcomeFailed      Outcome = "failed"
	OutcomeSkipped     Outcome = "skipped"
	OutcomeMissed      Outcome = "missed"
	OutcomeNeedsReauth Outcome = "needs-reauth"
	// OutcomeRunning is a run in progress. One still running after
	// MaxRunDuration, or left behind by a daemon that stopped, isn't healthy.
	OutcomeRunning Outcome = "running"
	// OutcomeQueued is a run waiting for its turn (the run queue, or the same
	// routine's previous run). Waiting doesn't count toward busy, the timeout
	// or the stuck limit.
	OutcomeQueued Outcome = "queued"
	// OutcomeStopped is a run stopped on request (`autono stop`); not a failure.
	OutcomeStopped Outcome = "stopped"
)

// MaxGaps is the most gaps one has: the latest, shown as "1000+"; working
// them out stops there. A backfill makes at most this many occurrences.
const MaxGaps = 1000

// GapCount is a number of gaps as shown: "1000+" past MaxGaps.
func GapCount(n int) string {
	if n >= MaxGaps {
		return fmt.Sprintf("%d+", MaxGaps)
	}
	return fmt.Sprint(n)
}

// Gap is an occurrence of a routine or a hook whose runs stand alone that
// no run succeeded at and I didn't dismiss.
type Gap struct {
	// Occurrence identifies it: a routine's time (RFC 3339), a hook's event
	// (<watcher>:<event ID>).
	Occurrence string `json:"occurrence"`
	// At is when it was due: its time, or the event's.
	At time.Time `json:"at"`
	// Trigger is where it comes from: schedule, backfill, or (a hook's)
	// event.
	Trigger string `json:"trigger" jsonschema:"enum=schedule,enum=backfill,enum=event"`
	// Outcome and Reason are its latest record's; with none, missed "not
	// run" (on its schedule) or no outcome, "not run yet" (backfilled).
	Outcome Outcome `json:"outcome,omitempty" jsonschema:"enum=missed,enum=failed,enum=needs-reauth,enum=skipped,enum=stopped"`
	Reason  string  `json:"reason,omitempty"`
	// Run is that record's history ID.
	Run string `json:"run,omitempty"`
}

// CatchingUp is a catch-up under way: of the gaps it took, how many were
// caught up (Done), failed (Failed) and are still to run (Left).
type CatchingUp struct {
	StartedAt time.Time `json:"startedAt"`
	Done      int       `json:"done"`
	Failed    int       `json:"failed"`
	Left      int       `json:"left"`
}

// Status is the whole record.
type Status struct {
	SchemaVersion int       `json:"schemaVersion"`
	UpdatedAt     time.Time `json:"updatedAt"`
	// ValidUntil is the scheduler's heartbeat: the status holds until then.
	// Past it (or absent), the core isn't responding.
	ValidUntil *time.Time `json:"validUntil,omitempty"`
	// Health is the app's verdict, from all that's true now: error while
	// anything is wrong (whatever else is true); attention while nothing
	// is, but something waits for me to see to it (a notification to
	// acknowledge, gaps to catch up); ok while routines
	// or hooks are on and fine; none while none is on.
	Health Health `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none"`
	// SetupLeft names the setup steps still to do (`setup --json`'s titles;
	// empty when setup is done). Unfinished setup makes health error.
	SetupLeft []string `json:"setupLeft,omitempty"`
	// PendingAcknowledgements is how many notifications wait for me to
	// acknowledge them; any makes health attention, unless something makes
	// it error.
	PendingAcknowledgements int `json:"pendingAcknowledgements,omitempty"`
	// Waiting are the first WaitingShown of them (`notifications list
	// --waiting` has them all), oldest first.
	Waiting []Waiting `json:"waiting,omitempty"`
	// Busy is true while a routine or hook is running, here or on a
	// connected remote (not counting runs stuck past MaxRunDuration);
	// frontends show activity from it.
	Busy bool `json:"busy"`
	// Summary is the state in a few words ("All good", "No routines
	// enabled"), for frontends to show when there are no reasons.
	Summary string `json:"summary,omitempty"`
	// Problem says why the scheduler can't work right now (e.g. the config
	// file doesn't load); set and cleared by the scheduler on every check.
	Problem  string    `json:"problem,omitempty"`
	Routines []Routine `json:"routines"`
	// Hooks are the hooks, as routines are: each with its last run, its
	// health and summary. A hook is never among Routines.
	Hooks []Routine `json:"hooks,omitempty"`
	// Reasons say why health is error or attention, in words, for frontends
	// to show as they are; empty when it's neither. They come from the same
	// rules as health: with error, those needing attention are among them.
	Reasons []Reason `json:"reasons,omitempty"`
	Remotes []Remote `json:"remotes,omitempty"`
}

// RemoteState is whether a remote's session is up.
type RemoteState string

// RemoteState values.
const (
	RemoteConnected    RemoteState = "connected"
	RemoteUnreachable  RemoteState = "unreachable"
	RemoteIncompatible RemoteState = "incompatible"
	RemoteUnknown      RemoteState = "unknown"
)

// Remote is another core's state as its session last gave it.
type Remote struct {
	Name                  string      `json:"name"`
	State                 RemoteState `json:"state" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Since                 time.Time   `json:"since"`
	LastSeen              *time.Time  `json:"lastSeen,omitempty"`
	Problem               string      `json:"problem,omitempty"`
	SchedulerAlive        bool        `json:"schedulerAlive"`
	Health                Health      `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none"`
	Reasons               []Reason    `json:"reasons,omitempty"`
	RowsRevision          int         `json:"rowsRevision"`
	NotificationsRevision int         `json:"notificationsRevision"`
	// Notifications and NotificationsWaiting count all of its notifications, and those waiting, as its last snapshot had them.
	Notifications        int `json:"notifications,omitempty"`
	NotificationsWaiting int `json:"notificationsWaiting,omitempty"`
	// Busy is its own status's, while it's connected and its scheduler runs.
	Busy bool `json:"busy,omitempty"`
}

// Reason is one thing making health error, or (Acknowledge) attention.
type Reason struct {
	// Routine it's about; empty for the scheduler itself.
	Routine string `json:"routine,omitempty"`
	// Hook is true when Routine names a hook, not a routine.
	Hook bool `json:"hook,omitempty"`
	// Watcher is the watcher it's about, when what's wrong is a watcher's
	// (failing, untrusted, paused, a permission it needs): one reason for
	// it, naming the hooks that listen to it, and Routine is empty.
	Watcher string `json:"watcher,omitempty"`
	// Text is a short headline ("standup failed"); Detail the full story (the
	// run's reason), for frontends to show on demand.
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	// Run is the run it's about (a history ID, as `runs show` takes), if any.
	Run string `json:"run,omitempty"`
	// Failed is true when it's about a run that failed, needs a sign-in,
	// or was skipped or missed: frontends mark it as failed (a red dot), and
	// choosing it shows the run in its routine's or hook's window.
	Failed bool `json:"failed,omitempty"`
	// Acknowledge is true when it's about notifications waiting for me to
	// acknowledge them: choosing it shows them (`notifications list
	// --waiting`), to acknowledge.
	Acknowledge bool `json:"acknowledge,omitempty"`
	// Setup is true when it's about setup steps still to do (turning on
	// what isn't trusted among them): choosing it opens setup.
	Setup bool `json:"setup,omitempty"`
	// Gaps is true when it's about a routine's or a hook's gaps to catch
	// up (attention): choosing it opens its screen on its gaps.
	Gaps   bool   `json:"gaps,omitempty"`
	Remote string `json:"remote,omitempty"`
}

// Waiting is a notification waiting for me to acknowledge it.
type Waiting struct {
	// ID is the notification's (`notifications ack <id>`).
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Routine is one routine's entry. Sync owns Enabled, NextRunAt and Problem
// (the routine's setup); Record owns LastRun.
type Routine struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Problem says why the routine can't be scheduled (e.g. its file doesn't
	// parse). It's current state, cleared as soon as the routine is fixed. A
	// hook's ends with what's wrong with its watcher, when something is:
	// "its watcher " and WatcherProblem.
	Problem string `json:"problem,omitempty"`
	// Watcher is the watcher a hook listens to, and WatcherProblem what's
	// wrong with it that keeps the hook from hearing its events (failing,
	// untrusted, paused, a permission it needs), said about the watcher
	// ("keys is failing: …"): the same for every hook on it, so it's one
	// reason, about the watcher, not one per hook.
	Watcher        string `json:"watcher,omitempty"`
	WatcherProblem string `json:"watcherProblem,omitempty"`
	// TurnOn is true when all that keeps it from running is that it, or its
	// watcher, isn't trusted: turning it on fixes it, setup lists it, and
	// it's no reason of its own (setup's reason covers it).
	TurnOn bool `json:"turnOn,omitempty"`
	// HealthResetAt is when the scheduler last found that a permission it
	// needs changed (its state, or which ones it needs): a run that started
	// before then no longer counts toward its health, which is none until it
	// runs again. Its runs stay in history as they were.
	HealthResetAt *time.Time `json:"healthResetAt,omitempty"`
	// NextRunAt is the next occurrence the scheduler will handle (enabled, scheduled
	// routines only). The scheduler moves it forward as soon as it picks an occurrence
	// up, so one more than SchedulerGrace in the past means it didn't.
	NextRunAt *time.Time `json:"nextRunAt,omitempty"`
	LastRun   *Run       `json:"lastRun,omitempty"`
	// Gaps is how many gaps it has (each-run stands-alone), and OldestGap
	// the oldest of them. A health reset doesn't clear them.
	Gaps      int  `json:"gaps,omitempty"`
	OldestGap *Gap `json:"oldestGap,omitempty"`
	// CatchingUp is its catch-up while one runs (`catch-up`); absent
	// otherwise.
	CatchingUp *CatchingUp `json:"catchingUp,omitempty"`
	// Health is the routine's own verdict: error when it makes the app's
	// health error; attention when nothing is wrong but it has gaps; ok
	// while it's enabled and fine; none while it's paused or, after a
	// health reset (with no gaps), until it runs again.
	Health Health `json:"health,omitempty"`
	// Summary is its state in a few words ("Next: tomorrow 09:20", "standup
	// failed", "Paused"), for frontends to show as is.
	Summary string `json:"summary,omitempty"`
	// Running is true while a run of it is going (not stuck): frontends
	// pulse its dot.
	Running bool `json:"running,omitempty"`
}

// Run is the most recent run of a routine.
type Run struct {
	// Trigger is what started the run: "schedule", "manual", "backfill" (a
	// routine's catch-up, as of its occurrence's time) or (a hook's) "event" (empty in records from before triggers were
	// recorded).
	Trigger string `json:"trigger,omitempty"`
	// For is the time the run is for (the time on its schedule, the backfilled day).
	For *time.Time `json:"for,omitempty"`
	// ID is the run's history ID (as `runs show` takes).
	ID string `json:"id,omitempty"`
	// SessionID is the run's saved agent CLI session (routines with
	// session: save): set when the run starts if the app picks its ID, when
	// it ends if the CLI does (Backend says which CLI resumes it).
	SessionID string `json:"sessionId,omitempty"`
	// Backend is the model backend running it, or that ran it (llm.backend's
	// value), once it got as far as the model.
	Backend string `json:"backend,omitempty"`
	// Folder is the folder the run worked in (where its session resumes
	// from), unless it was an empty temporary one.
	Folder     string     `json:"folder,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	// Deadline is when a running run is stopped (its routine's timeout).
	Deadline *time.Time `json:"deadline,omitempty"`
	// QueuedAt is when the run started waiting for its turn, if it had to.
	QueuedAt *time.Time `json:"queuedAt,omitempty"`
	Outcome  Outcome    `json:"outcome" jsonschema:"enum=success,enum=failed,enum=skipped,enum=missed,enum=needs-reauth,enum=running,enum=queued,enum=stopped"`
	Reason   string     `json:"reason,omitempty"`
}

// LastRun is a routine's (or a hook's) last run; nil when it has none, or
// there's no status.
func (s *Status) LastRun(routine string) *Run {
	return s.Entry(routine).LastRun
}

// Entry is a routine's (or a hook's) entry; empty when it has none, or
// there's no status.
func (s *Status) Entry(routine string) Routine {
	if s != nil {
		for _, list := range [][]Routine{s.Routines, s.Hooks} {
			for _, r := range list {
				if r.Name == routine {
					return r
				}
			}
		}
	}
	return Routine{}
}
