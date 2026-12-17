package runstatus

import (
	"strconv"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const SchemaVersion = 4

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

func (o Outcome) Health() Health {
	switch o {
	case OutcomeFailed, OutcomeNeedsReauth, OutcomeMissed, OutcomeSkipped:
		return HealthError
	case "":
		return HealthNone
	}
	return HealthOK
}

func (o Outcome) Started() bool { return o != OutcomeMissed && o != OutcomeSkipped }

const MaxGaps = 1000

func GapCount(n int) string {
	if n >= MaxGaps {
		return strconv.Itoa(MaxGaps) + "+"
	}
	return strconv.Itoa(n)
}

type Gap struct {
	Occurrence string    `json:"occurrence" desc:"Occurrence identifies it: its time (RFC 3339) on a schedule, its\nevent (<stream>:<event ID>) on events."`
	At         time.Time `json:"at" desc:"At is when it was due: its time, or the event's."`
	Origin     string    `json:"origin" jsonschema:"enum=schedule,enum=backfill,enum=event" desc:"Origin is where it comes from: schedule, backfill, or (on events)\nevent."`
	Outcome    Outcome   `json:"outcome,omitempty" jsonschema:"enum=missed,enum=failed,enum=needs-reauth,enum=skipped,enum=stopped" desc:"Outcome and Reason are its latest record's; with none, missed \"not\nrun\" (on its schedule) or no outcome, \"not run yet\" (backfilled)."`
	Reason     string    `json:"reason,omitempty"`
	ReasonSays said.Text `json:"reasonSays,omitzero" desc:"ReasonSays is Reason as a value (its kind and what it's about), when the\ncore gave it one; frontends read Reason."`
	Run        string    `json:"run,omitempty" desc:"Run is that record's history ID."`
	Health     Health    `json:"health,omitempty" desc:"Health is its outcome's: what colour to show it in."`
}

type CatchingUp struct {
	StartedAt time.Time `json:"startedAt"`
	Done      int       `json:"done"`
	Failed    int       `json:"failed"`
	Left      int       `json:"left"`
	Text      string    `json:"text,omitempty" desc:"Text says how far it got, in words (\"Caught up 3 of 10; 1 failed\")."`
}

type Status struct {
	SchemaVersion           int        `json:"schemaVersion"`
	UpdatedAt               time.Time  `json:"updatedAt"`
	ValidUntil              *time.Time `json:"validUntil,omitempty" desc:"ValidUntil is the daemon's heartbeat: the status holds until then.\nPast it (or absent), the core isn't responding."`
	Health                  Health     `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is the app's verdict: the worst of its own problems, the\nautomations that are on and the remotes (error, or attention while\nnothing is wrong but something waits for me: a notification to\nacknowledge, gaps to catch up); ok while what runs is on and fine;\nnone while none is on."`
	Setup                   int        "json:\"setup,omitempty\" desc:\"Setup is how many of the problems are setup's (`setup`\\nlists them); none when setup is done.\""
	PendingAcknowledgements int        `json:"pendingAcknowledgements,omitempty" desc:"PendingAcknowledgements is how many notifications wait for me to\nacknowledge them; any makes health attention, unless something makes\nit error."`
	Open                    Target     `json:"open" desc:"Open is what opening the app shows: setup while a setup problem is open\n(show-setup), else the app's main window (show-app)."`
	Waiting                 []Waiting  "json:\"waiting,omitempty\" desc:\"Waiting are the first WaitingShown of them (`notifications list\\n--waiting` has them all), oldest first.\""
	Busy                    bool       `json:"busy" desc:"Busy is true while one of its entries is running (not counting runs\nstuck past MaxRunDuration): frontends show activity from it."`
	Summary                 string     `json:"summary,omitempty" desc:"Summary is the state in a few words: its worst problem, or (\"All good\") when it has none."`
	Entries                 []Entry    `json:"routines" desc:"Entries are everything that runs, here and on the remotes, in the\norder of what matters most: those running, then those with a problem,\nthen the rest, each this core's own first, then by name. Each has its\nlast run, its health and summary; one that listens to a stream has\nStream."`
	Reasons                 []Reason   `json:"reasons,omitempty" desc:"Reasons are the problems that make health error or attention, each\nonce however many things it holds up, in words for frontends to show as\nthey are; empty when it's neither."`
	Remotes                 []Remote   `json:"remotes,omitempty"`
	Nodes                   []Node     `json:"nodes,omitempty" desc:"Nodes are every node at and below the one asked about, with detail all:\neach with its own verdict, its own problems and what below it stops it."`
}

type Detail string

const (
	DetailLine     Detail = "line"
	DetailProblems Detail = "problems"
	DetailAll      Detail = "all"
)

var Details = []Detail{DetailLine, DetailProblems, DetailAll}

type Node struct {
	Key      string   `json:"key" desc:"Key names it in the tree, unique there: its kind and name\n(\"automation:standup\", \"sign-in:google\"), or core for the app."`
	Name     string   `json:"name"`
	Health   Health   `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its own verdict: the worst of its own problems (and its runs',\nfor an automation), not counting what's below it."`
	Held     bool     `json:"held,omitempty" desc:"Held is true while its verdict is passing: a run of it is going, or it's\npaused. A change in it then isn't one to tell."`
	Problems []Reason `json:"problems,omitempty" desc:"Problems are its own, each with its fix."`
	Unmet    []string `json:"unmet,omitempty" desc:"Unmet are the keys of the nodes below it whose problems stop it."`
	Below    []string `json:"below,omitempty" desc:"Below are the keys of the nodes directly below it."`
	Target   Target   `json:"target" desc:"Target is what choosing it shows."`
}

type RemoteState string

const (
	RemoteConnected    RemoteState = "connected"
	RemoteUnreachable  RemoteState = "unreachable"
	RemoteIncompatible RemoteState = "incompatible"
	RemoteUnknown      RemoteState = "unknown"
)

type Remote struct {
	Name        string      `json:"name"`
	Destination string      `json:"destination,omitempty" desc:"Destination and Command are how it's reached: the ssh destination, and\nits core's command there."`
	Command     string      `json:"command,omitempty"`
	App         string      `json:"app,omitempty" desc:"App is its app's name when it's another app built on the same engine."`
	Version     string      `json:"version,omitempty" desc:"Version is its core's, as it last said."`
	State       RemoteState `json:"state" jsonschema:"enum=connected,enum=unreachable,enum=incompatible,enum=unknown" desc:"State is how its session stands: unknown until the daemon has tried it."`
	Since       time.Time   `json:"since,omitzero" desc:"Since is when it got to State."`
	Problem     string      `json:"problem,omitempty" desc:"Problem is what its session last said went wrong, as it said it."`
	Health      Health      `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none"`
	Reasons     []Reason    `json:"reasons,omitempty"`
	Text        string      `json:"text,omitempty" desc:"Text heads its section, under its name: its worst problem, or StateText\nwhen it has none."`
	StateText   string      `json:"stateText,omitempty" desc:"StateText says State, its version (after App, if any) and since when, in words\n(\"connected · 6.6.0 · since Today at 09:20\")."`
}

func (r Remote) Down() bool { return r.State == RemoteUnreachable || r.State == RemoteIncompatible }

type Target struct {
	Action  string `json:"action" jsonschema:"enum=open-url,enum=show-run,enum=show-stream,enum=show-updates,enum=show-setup,enum=show-notifications,enum=show-remotes,enum=show-app" desc:"Action is what choosing it shows, worked out by the core: open-url\n(open URL with the system's default handler), show-run (Hook's\nwindow, on Run if there's one, on its gaps with Gaps), show-stream\n(Stream's window), show-updates (the app's updates), show-setup\n(setup), show-notifications (the notifications waiting for me to\nacknowledge them), show-remotes (Remote, among the remotes) or show-app\n(the app). Frontends map it one to one."`
	URL     string `json:"url,omitempty" desc:"URL, for open-url: an http or https link."`
	Hook    string "json:\"routine,omitempty\" desc:\"Hook and Run (a history ID, as `runs show` takes it) are what it's about.\""
	Section string `json:"section,omitempty" jsonschema:"enum=routines,enum=hooks" desc:"Section is the section Hook is shown in."`
	Run     string `json:"run,omitempty"`
	Gaps    bool   `json:"gaps,omitempty" desc:"Gaps is true, with show-run, when it's about its gaps: show its window\non them."`
	Stream  string `json:"stream,omitempty" desc:"Stream is the stream it's about."`
	Remote  string `json:"remote,omitempty" desc:"Remote is the remote it's about, or the one it comes from."`
	Review  bool   `json:"review,omitempty" desc:"Review is true, with show-run, when it's about neither a run nor gaps:\nshow its window on its review."`
}

var Actions = []string{"open-url", "show-run", "show-stream", "show-updates", "show-setup", "show-notifications", "show-remotes", "show-app"}

func (t Target) Aimed(otherwise string) Target {
	switch {
	case t.URL != "":
		t.Action = "open-url"
	case t.Hook != "" || t.Run != "":
		t.Action = "show-run"
		t.Review = t.Hook != "" && t.Run == "" && !t.Gaps
	case t.Stream != "":
		t.Action = "show-stream"
	default:
		t.Action = otherwise
	}
	return t
}

type Reason struct {
	Target
	Text   string `json:"text" desc:"Text says what's wrong (\"standup failed\", \"the app mail isn't installed\");\nDetail how to fix it, when there's a fix, for frontends to show on demand."`
	Detail string `json:"detail,omitempty"`
	Health Health `json:"health" jsonschema:"enum=error,enum=attention" desc:"Health is its severity: error, or attention (gaps to catch up,\nnotifications to acknowledge)."`
	Failed bool   `json:"failed,omitempty" desc:"Failed is true when it's about a run that didn't succeed: frontends\nmark it as a failed run."`
	Setup  bool   `json:"setup,omitempty" desc:"Setup is true for a problem only I can set up (setup lists it)."`
}

type Problem struct {
	Text  string `json:"text" desc:"Text says what's wrong, as a sentence would; Fix the command or step\nthat fixes it, when there is one."`
	Fix   string `json:"fix,omitempty"`
	Setup bool   `json:"setup,omitempty" desc:"Setup is true for a one-time step only I can take (trust it, sign in,\nallow a permission), which setup lists."`
}

type Waiting struct {
	ID    string "json:\"id\" desc:\"ID is the notification's (`notifications ack <id>`).\""
	Title string `json:"title"`
}

type Shown struct {
	Section      string `json:"section" jsonschema:"enum=routines,enum=hooks" desc:"Section is which of the two it is shown as: one for what runs on a\nschedule, or by hand, the other for what runs on a stream's events.\nSectionTitle names it (\"Routine\", \"Hook\"), and Icon is what it's\nshown with: routine (a clock) or hook (a bolt)."`
	SectionTitle string `json:"sectionTitle"`
	Noun         string `json:"noun" desc:"Noun is its kind in a sentence (\"routine\", \"hook\")."`
	Icon         string `json:"icon" jsonschema:"enum=clock,enum=bolt"`
}

type Ran struct {
	LastRun       *Run        `json:"lastRun,omitempty" desc:"LastRun is its latest run."`
	Gaps          int         `json:"gaps,omitempty" desc:"Gaps is how many gaps it has (each-run stands-alone), and OldestGap\nthe oldest of them. A health reset doesn't clear them."`
	OldestGap     *Gap        `json:"oldestGap,omitempty"`
	CatchingUp    *CatchingUp "json:\"catchingUp,omitempty\" desc:\"CatchingUp is its catch-up while one runs (`catch-up`); absent\\notherwise.\""
	HealthResetAt *time.Time  `json:"healthResetAt,omitempty" desc:"HealthResetAt is when the daemon last found that a permission it\nneeds changed (its state, or which ones it needs): a run that started\nbefore then no longer counts toward its health, which is none until it\nruns again. Its runs stay in history as they were."`
}

type Entry struct {
	Name   string `json:"name"`
	Remote string `json:"remote,omitempty" desc:"Remote is the remote it runs on, as its status last said; absent for this\ncore's own. Its name, and the names in its target and last run, are then\nqualified (<remote>:<name>)."`
	Shown
	Ran
	Enabled   bool       `json:"enabled"`
	Problems  []Problem  `json:"problems,omitempty" desc:"Problems are why it can't run, or what would fail when it runs (its\nfile or settings broken, it or what it depends on not trusted, a\nsign-in missing, its stream failing, ...): current state, gone as\nsoon as each is fixed."`
	Stream    string     `json:"stream,omitempty" desc:"Stream is the stream it listens to (on events)."`
	NextRunAt *time.Time `json:"nextRunAt,omitempty" desc:"NextRunAt is the next occurrence the daemon will handle (enabled and\nscheduled only). One more than SchedulerGrace in the past means it\ndidn't."`
	GapsText  string     `json:"gapsText,omitempty" desc:"GapsText says Gaps in words, with the count (\"1000+ runs to catch\nup, the oldest …\")."`
	Health    Health     `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its own verdict: the worst of its problems, its runs' and\nthose of what it needs; ok while it's enabled and fine; none while it's\npaused or, after a health reset (with no gaps), until it runs again."`
	Summary   string     `json:"summary,omitempty" desc:"Summary is its state in a few words (\"Next: tomorrow 09:20\", \"standup\nfailed\", \"Paused\"), for frontends to show as is."`
	Target    Target     `json:"target" desc:"Target is what choosing its row shows: its window, on its review."`
	Running   bool       `json:"running,omitempty" desc:"Running is true while a run of it is going (not stuck): frontends\npulse its dot."`
}

type Run struct {
	ID           string     "json:\"id,omitempty\" desc:\"ID is the run's history ID, \\\"<name>/<started>\\\" (as `runs show` takes it),\\ne.g. \\\"standup/2026-11-19T092022\\\".\""
	Hook         string     `json:"routine,omitempty"`
	Origin       string     `json:"origin,omitempty" desc:"Origin is what started the run: \"schedule\", \"manual\", \"backfill\" (a\ncatch-up of one on a schedule, as of its occurrence's time) or\n\"event\" (one on events)."`
	OccurrenceID string     `json:"occurrenceId,omitempty" desc:"OccurrenceID identifies the occurrence, e.g. \"schedule:2026-11-19T09:20:00\"."`
	For          *time.Time `json:"for,omitempty" desc:"For is the time the run is for: the time on its schedule, the occurrence a\ncatch-up ran, or the start of a manual run. Its inputs (today, since) follow it."`
	Occurrence   string     `json:"occurrence,omitempty" desc:"Occurrence is the one time it was due that the run is about: its\nFor (occurrence.Key) on a schedule, or its event (<stream>:<event ID>,\nits batch's latest) on events."`
	Dismissed    bool       `json:"dismissed,omitempty" desc:"Dismissed is true, when it's shown, for a run whose occurrence I\ndismissed; never kept."`
	SessionID    string     `json:"sessionId,omitempty" desc:"SessionID is the run's saved agent CLI session (prompts with\nsession: save): set when the run starts if the app picks its ID, when\nit ends if the CLI does (Backend says which CLI resumes it)."`
	Backend      string     `json:"backend,omitempty" desc:"Backend is the model backend running it, or that ran it (llm.backend's\nvalue), once it got as far as the model."`
	Folder       string     `json:"folder,omitempty" desc:"Folder is the folder the run worked in (where its session resumes\nfrom), unless it was an empty temporary one."`
	StartedAt    time.Time  `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
	Deadline     *time.Time `json:"deadline,omitempty" desc:"Deadline is when a running run is stopped (its timeout)."`
	QueuedAt     *time.Time `json:"queuedAt,omitempty" desc:"QueuedAt is when the run started waiting for its turn, if it had to."`
	Outcome      Outcome    `json:"outcome" jsonschema:"enum=success,enum=failed,enum=skipped,enum=missed,enum=needs-reauth,enum=running,enum=queued,enum=stopped" desc:"Outcome and Reason are the run's result."`
	Reason       string     `json:"reason,omitempty"`
	ReasonSays   said.Text  `json:"reasonSays,omitzero" desc:"ReasonSays is Reason as a value (its kind and what it's about), when the\ncore gave it one; frontends read Reason."`
	Health       Health     `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=none" desc:"Health is its outcome's: error for one that didn't succeed (failed,\nneeded a sign-in, missed, skipped), ok otherwise; frontends colour by it\nalone."`
}

func (s *Status) LastRun(hook string) *Run {
	return s.Entry(hook).LastRun
}

func (s *Status) Entry(name string) Entry {
	if s != nil {
		for _, r := range s.Entries {
			if r.Name == name {
				return r
			}
		}
	}
	return Entry{}
}
