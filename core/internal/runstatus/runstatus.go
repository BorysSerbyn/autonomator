package runstatus

import (
	"cmp"
	"encoding/json"
	"fmt"
	"time"
)

const SchemaVersion = 2

type Health string

const (
	HealthOK        Health = "ok"
	HealthError     Health = "error"
	HealthAttention Health = "attention"
	HealthNone      Health = "none"
)

const SchedulerGrace = 2 * time.Minute

const StuckGrace = 5 * time.Minute

const MaxRunDuration = 25 * time.Minute

type Outcome string

const (
	OutcomeSuccess     Outcome = "success"
	OutcomeFailed      Outcome = "failed"
	OutcomeSkipped     Outcome = "skipped"
	OutcomeMissed      Outcome = "missed"
	OutcomeNeedsReauth Outcome = "needs-reauth"
	OutcomeRunning     Outcome = "running"
	OutcomeQueued      Outcome = "queued"
	OutcomeStopped     Outcome = "stopped"
)

const MaxGaps = 1000

func GapCount(n int) string {
	if n >= MaxGaps {
		return fmt.Sprintf("%d+", MaxGaps)
	}
	return fmt.Sprint(n)
}

type Gap struct {
	Occurrence string    `json:"occurrence" desc:"Occurrence identifies it: a routine's time (RFC 3339), a hook's event\n(<stream>:<event ID>)."`
	At         time.Time `json:"at" desc:"At is when it was due: its time, or the event's."`
	Trigger    string    `json:"trigger" jsonschema:"enum=schedule,enum=backfill,enum=event" desc:"Trigger is where it comes from: schedule, backfill, or (a hook's)\nevent."`
	Outcome    Outcome   `json:"outcome,omitempty" jsonschema:"enum=missed,enum=failed,enum=needs-reauth,enum=skipped,enum=stopped" desc:"Outcome and Reason are its latest record's; with none, missed \"not\nrun\" (on its schedule) or no outcome, \"not run yet\" (backfilled)."`
	Reason     string    `json:"reason,omitempty"`
	Run        string    `json:"run,omitempty" desc:"Run is that record's history ID."`
}

type CatchingUp struct {
	StartedAt time.Time `json:"startedAt"`
	Done      int       `json:"done"`
	Failed    int       `json:"failed"`
	Left      int       `json:"left"`
}

type Status struct {
	SchemaVersion           int        `json:"schemaVersion"`
	UpdatedAt               time.Time  `json:"updatedAt"`
	ValidUntil              *time.Time `json:"validUntil,omitempty" desc:"ValidUntil is the scheduler's heartbeat: the status holds until then.\nPast it (or absent), the core isn't responding."`
	Health                  Health     `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is the app's verdict, from all that's true now: error while\nanything is wrong (whatever else is true); attention while nothing\nis, but something waits for me to see to it (a notification to\nacknowledge, gaps to catch up); ok while routines\nor hooks are on and fine; none while none is on."`
	SetupLeft               []string   "json:\"setupLeft,omitempty\" desc:\"SetupLeft names the setup steps still to do (`setup --json`'s titles;\\nempty when setup is done). Unfinished setup makes health error.\""
	PendingAcknowledgements int        `json:"pendingAcknowledgements,omitempty" desc:"PendingAcknowledgements is how many notifications wait for me to\nacknowledge them; any makes health attention, unless something makes\nit error."`
	Waiting                 []Waiting  "json:\"waiting,omitempty\" desc:\"Waiting are the first WaitingShown of them (`notifications list\\n--waiting` has them all), oldest first.\""
	Busy                    bool       `json:"busy" desc:"Busy is true while a routine or hook is running, here or on a\nconnected remote (not counting runs stuck past MaxRunDuration);\nfrontends show activity from it."`
	Summary                 string     `json:"summary,omitempty" desc:"Summary is the state in a few words (\"All good\", \"No routines\nenabled\"), for frontends to show when there are no reasons."`
	Problem                 string     `json:"problem,omitempty" desc:"Problem says why the scheduler can't work right now (e.g. the config\nfile doesn't load); set and cleared by the scheduler on every check."`
	Routines                []Routine  `json:"routines"`
	Hooks                   []Routine  `json:"hooks,omitempty" desc:"Hooks are the hooks, as routines are: each with its last run, its\nhealth and summary. A hook is never among Routines."`
	Reasons                 []Reason   `json:"reasons,omitempty" desc:"Reasons say why health is error or attention, in words, for frontends\nto show as they are; empty when it's neither. They come from the same\nrules as health: with error, those needing attention are among them."`
	Remotes                 []Remote   `json:"remotes,omitempty"`
}

type RemoteState string

const (
	RemoteConnected    RemoteState = "connected"
	RemoteUnreachable  RemoteState = "unreachable"
	RemoteIncompatible RemoteState = "incompatible"
	RemoteUnknown      RemoteState = "unknown"
)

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
	Notifications         int         `json:"notifications,omitempty" desc:"Notifications and NotificationsWaiting count all of its notifications, and those waiting, as its last snapshot had them."`
	NotificationsWaiting  int         `json:"notificationsWaiting,omitempty"`
	Busy                  bool        `json:"busy,omitempty" desc:"Busy is its own status's, while it's connected and its scheduler runs."`
}

type Reason struct {
	Routine     string `json:"routine,omitempty" desc:"Routine it's about; empty for the scheduler itself."`
	Hook        bool   `json:"hook,omitempty" desc:"Hook is true when Routine names a hook, not a routine."`
	Stream      string `json:"stream,omitempty" desc:"Stream is the stream it's about, when what's wrong is a stream's\n(failing, untrusted, paused, a permission it needs): one reason for\nit, naming the hooks that listen to it, and Routine is empty."`
	Text        string `json:"text" desc:"Text is a short headline (\"standup failed\"); Detail the full story (the\nrun's reason), for frontends to show on demand."`
	Detail      string `json:"detail,omitempty"`
	Run         string "json:\"run,omitempty\" desc:\"Run is the run it's about (a history ID, as `runs show` takes), if any.\""
	Failed      bool   `json:"failed,omitempty" desc:"Failed is true when it's about a run that failed, needs a sign-in,\nor was skipped or missed: frontends mark it as failed (a red dot), and\nchoosing it shows the run in its routine's or hook's window."`
	Acknowledge bool   "json:\"acknowledge,omitempty\" desc:\"Acknowledge is true when it's about notifications waiting for me to\\nacknowledge them: choosing it shows them (`notifications list\\n--waiting`), to acknowledge.\""
	Setup       bool   `json:"setup,omitempty" desc:"Setup is true when it's about setup steps still to do (turning on\nwhat isn't trusted among them): choosing it opens setup."`
	Gaps        bool   `json:"gaps,omitempty" desc:"Gaps is true when it's about a routine's or a hook's gaps to catch\nup (attention): choosing it opens its screen on its gaps."`
	Remote      string `json:"remote,omitempty"`
}

func (r *Reason) UnmarshalJSON(b []byte) error {
	type plain Reason
	var v struct {
		plain
		Watcher string `json:"watcher"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*r = Reason(v.plain)
	r.Stream = cmp.Or(r.Stream, v.Watcher)
	return nil
}

func (r *Routine) UnmarshalJSON(b []byte) error {
	type plain Routine
	var v struct {
		plain
		Watcher        string `json:"watcher"`
		WatcherProblem string `json:"watcherProblem"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*r = Routine(v.plain)
	r.Stream, r.StreamProblem = cmp.Or(r.Stream, v.Watcher), cmp.Or(r.StreamProblem, v.WatcherProblem)
	return nil
}

type Waiting struct {
	ID    string "json:\"id\" desc:\"ID is the notification's (`notifications ack <id>`).\""
	Title string `json:"title"`
}

type Routine struct {
	Name          string      `json:"name"`
	Enabled       bool        `json:"enabled"`
	Problem       string      `json:"problem,omitempty" desc:"Problem says why the routine can't be scheduled (e.g. its file doesn't\nparse). It's current state, cleared as soon as the routine is fixed. A\nhook's ends with what's wrong with its stream, when something is:\n\"its stream \" and StreamProblem."`
	Stream        string      `json:"stream,omitempty" desc:"Stream is the stream a hook listens to, and StreamProblem what's\nwrong with it that keeps the hook from hearing its events (failing,\nuntrusted, paused, a permission it needs), said about the stream\n(\"keys is failing: …\"): the same for every hook on it, so it's one\nreason, about the stream, not one per hook."`
	StreamProblem string      `json:"streamProblem,omitempty"`
	TurnOn        bool        `json:"turnOn,omitempty" desc:"TurnOn is true when all that keeps it from running is that it, or its\nstream, isn't trusted: turning it on fixes it, setup lists it, and\nit's no reason of its own (setup's reason covers it)."`
	HealthResetAt *time.Time  `json:"healthResetAt,omitempty" desc:"HealthResetAt is when the scheduler last found that a permission it\nneeds changed (its state, or which ones it needs): a run that started\nbefore then no longer counts toward its health, which is none until it\nruns again. Its runs stay in history as they were."`
	NextRunAt     *time.Time  `json:"nextRunAt,omitempty" desc:"NextRunAt is the next occurrence the scheduler will handle (enabled, scheduled\nroutines only). The scheduler moves it forward as soon as it picks an occurrence\nup, so one more than SchedulerGrace in the past means it didn't."`
	LastRun       *Run        `json:"lastRun,omitempty"`
	Gaps          int         `json:"gaps,omitempty" desc:"Gaps is how many gaps it has (each-run stands-alone), and OldestGap\nthe oldest of them. A health reset doesn't clear them."`
	OldestGap     *Gap        `json:"oldestGap,omitempty"`
	CatchingUp    *CatchingUp "json:\"catchingUp,omitempty\" desc:\"CatchingUp is its catch-up while one runs (`catch-up`); absent\\notherwise.\""
	Health        Health      `json:"health,omitempty" desc:"Health is the routine's own verdict: error when it makes the app's\nhealth error; attention when nothing is wrong but it has gaps; ok\nwhile it's enabled and fine; none while it's paused or, after a\nhealth reset (with no gaps), until it runs again."`
	Summary       string      `json:"summary,omitempty" desc:"Summary is its state in a few words (\"Next: tomorrow 09:20\", \"standup\nfailed\", \"Paused\"), for frontends to show as is."`
	Running       bool        `json:"running,omitempty" desc:"Running is true while a run of it is going (not stuck): frontends\npulse its dot."`
}

type Run struct {
	Trigger    string     `json:"trigger,omitempty" desc:"Trigger is what started the run: \"schedule\", \"manual\", \"backfill\" (a\nroutine's catch-up, as of its occurrence's time) or (a hook's) \"event\" (empty in records from before triggers were\nrecorded)."`
	For        *time.Time `json:"for,omitempty" desc:"For is the time the run is for (the time on its schedule, the backfilled day)."`
	ID         string     "json:\"id,omitempty\" desc:\"ID is the run's history ID (as `runs show` takes).\""
	SessionID  string     `json:"sessionId,omitempty" desc:"SessionID is the run's saved agent CLI session (routines with\nsession: save): set when the run starts if the app picks its ID, when\nit ends if the CLI does (Backend says which CLI resumes it)."`
	Backend    string     `json:"backend,omitempty" desc:"Backend is the model backend running it, or that ran it (llm.backend's\nvalue), once it got as far as the model."`
	Folder     string     `json:"folder,omitempty" desc:"Folder is the folder the run worked in (where its session resumes\nfrom), unless it was an empty temporary one."`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Deadline   *time.Time `json:"deadline,omitempty" desc:"Deadline is when a running run is stopped (its routine's timeout)."`
	QueuedAt   *time.Time `json:"queuedAt,omitempty" desc:"QueuedAt is when the run started waiting for its turn, if it had to."`
	Outcome    Outcome    `json:"outcome" jsonschema:"enum=success,enum=failed,enum=skipped,enum=missed,enum=needs-reauth,enum=running,enum=queued,enum=stopped"`
	Reason     string     `json:"reason,omitempty"`
}

func (s *Status) LastRun(routine string) *Run {
	return s.Entry(routine).LastRun
}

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
