package runstatus

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const SchemaVersion = 3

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

func (o Outcome) Said() string {
	switch o {
	case OutcomeNeedsReauth:
		return "needs a sign-in"
	case OutcomeMissed:
		return "missed its run"
	case OutcomeSkipped:
		return "was skipped"
	case OutcomeFailed:
		return "failed"
	case OutcomeRunning:
		return "is running"
	case OutcomeQueued:
		return "is waiting for its turn"
	case OutcomeStopped:
		return "was stopped"
	}
	return "succeeded"
}

func (o Outcome) Started() bool { return o != OutcomeMissed && o != OutcomeSkipped }

const MaxGaps = 1000

func GapCount(n int) string {
	if n >= MaxGaps {
		return fmt.Sprintf("%d+", MaxGaps)
	}
	return fmt.Sprint(n)
}

type Gap struct {
	Occurrence string    `json:"occurrence" desc:"Occurrence identifies it: its time (RFC 3339) on a schedule, its\nevent (<stream>:<event ID>) on events."`
	At         time.Time `json:"at" desc:"At is when it was due: its time, or the event's."`
	Origin     string    `json:"origin" jsonschema:"enum=schedule,enum=backfill,enum=event" desc:"Origin is where it comes from: schedule, backfill, or (on events)\nevent."`
	Outcome    Outcome   `json:"outcome,omitempty" jsonschema:"enum=missed,enum=failed,enum=needs-reauth,enum=skipped,enum=stopped" desc:"Outcome and Reason are its latest record's; with none, missed \"not\nrun\" (on its schedule) or no outcome, \"not run yet\" (backfilled)."`
	Reason     string    `json:"reason,omitempty"`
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

func (c *CatchingUp) said() {
	c.Text = fmt.Sprintf("Caught up %d of %d", c.Done, c.Done+c.Failed+c.Left)
	if c.Failed > 0 {
		c.Text += fmt.Sprintf("; %d failed", c.Failed)
	}
}

type Status struct {
	SchemaVersion           int        `json:"schemaVersion"`
	UpdatedAt               time.Time  `json:"updatedAt"`
	ValidUntil              *time.Time `json:"validUntil,omitempty" desc:"ValidUntil is the scheduler's heartbeat: the status holds until then.\nPast it (or absent), the core isn't responding."`
	Health                  Health     `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is the app's verdict, from all that's true now: error while\nanything is wrong (whatever else is true); attention while nothing\nis, but something waits for me to see to it (a notification to\nacknowledge, gaps to catch up); ok while what runs is on and fine; none while none is on."`
	SetupLeft               []string   "json:\"setupLeft,omitempty\" desc:\"SetupLeft names the setup steps still to do (`setup --json`'s titles;\\nempty when setup is done). Unfinished setup makes health error.\""
	PendingAcknowledgements int        `json:"pendingAcknowledgements,omitempty" desc:"PendingAcknowledgements is how many notifications wait for me to\nacknowledge them; any makes health attention, unless something makes\nit error."`
	Waiting                 []Waiting  "json:\"waiting,omitempty\" desc:\"Waiting are the first WaitingShown of them (`notifications list\\n--waiting` has them all), oldest first.\""
	Busy                    bool       `json:"busy" desc:"Busy is true while something is running, here or on a\nconnected remote (not counting runs stuck past MaxRunDuration);\nfrontends show activity from it."`
	Summary                 string     `json:"summary,omitempty" desc:"Summary is the state in a few words (\"All good\"), for frontends to show when there are no reasons."`
	Problem                 string     `json:"problem,omitempty" desc:"Problem says why the scheduler can't work right now (e.g. the config\nfile doesn't load); set and cleared by the scheduler on every check."`
	Entries                 []Entry    `json:"routines" desc:"Entries are everything that runs, by name: each with its last run,\nits health and summary; one that listens to a stream has Stream."`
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
	Destination           string      `json:"destination,omitempty" desc:"Destination and Command are how it's reached: the ssh destination, and\nits core's command there."`
	Command               string      `json:"command,omitempty"`
	Version               string      `json:"version,omitempty" desc:"Version is its core's, as it last said."`
	State                 RemoteState `json:"state" jsonschema:"enum=connected,enum=unreachable,enum=incompatible,enum=unknown" desc:"State is how its session stands: unknown until the scheduler has tried it."`
	Since                 time.Time   `json:"since,omitzero" desc:"Since is when it got to State."`
	LastSeen              *time.Time  `json:"lastSeen,omitempty"`
	Problem               string      `json:"problem,omitempty" desc:"Problem is what its session last said went wrong, as it said it."`
	SchedulerAlive        bool        `json:"schedulerAlive"`
	Health                Health      `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none"`
	Reasons               []Reason    `json:"reasons,omitempty"`
	RowsRevision          int         `json:"rowsRevision"`
	NotificationsRevision int         `json:"notificationsRevision"`
	Notifications         int         `json:"notifications,omitempty" desc:"Notifications and NotificationsWaiting count all of its notifications, and those waiting, as its last snapshot had them."`
	NotificationsWaiting  int         `json:"notificationsWaiting,omitempty"`
	Busy                  bool        `json:"busy,omitempty" desc:"Busy is its own status's, while it's connected and its scheduler runs."`
	StateText             string      `json:"stateText,omitempty" desc:"StateText says State, its version and since when, in words\n(\"connected · 6.6.0 · since Today at 09:20\")."`
}

func (r Remote) Said(now time.Time) string {
	parts := []string{string(r.State)}
	if r.Version != "" {
		parts = append(parts, r.Version)
	}
	if !r.Since.IsZero() {
		parts = append(parts, "since "+words.When(r.Since, now))
	}
	return strings.Join(parts, " · ")
}

func (r Remote) Down(now time.Time) (text, fix string) {
	check := "`" + product.Command + " remotes check " + r.Name + "`"
	switch {
	case r.State == RemoteUnreachable:
		return fmt.Sprintf("%s can't be reached (since %s)", r.Name, when(r.Since, now)),
			"run `ssh " + r.Destination + "` yourself to see why, then " + check
	case r.State == RemoteIncompatible:
		return fmt.Sprintf("%s runs an incompatible version (since %s)", r.Name, when(r.Since, now)),
			"update " + product.Name + " here or on " + r.Name + ", so both speak the same protocol"
	case r.State != RemoteConnected:
		return r.Name + " isn't connected", check
	case !r.SchedulerAlive:
		return r.Name + "'s scheduler isn't running", "`" + product.Command + " login-items start` on " + r.Name
	}
	return "", ""
}

type Target struct {
	Action  string   `json:"action" jsonschema:"enum=open-url,enum=show-run,enum=show-stream,enum=show-updates,enum=show-setup,enum=show-notifications,enum=show-remotes,enum=show-app" desc:"Action is what choosing it shows, worked out by the core: open-url\n(open URL with the system's default handler), show-run (Hook's\nwindow, on Run if there's one, on its gaps with Gaps), show-stream\n(Stream's window), show-updates (the app's updates), show-setup\n(setup), show-notifications (the notifications waiting for me to\nacknowledge them), show-remotes (Remote, among the remotes) or show-app\n(the app). Frontends map it one to one."`
	URL     string   `json:"url,omitempty" desc:"URL, for open-url: an http or https link."`
	Hook    string   "json:\"routine,omitempty\" desc:\"Hook and Run (a history ID, as `runs show` takes it) are what it's about.\""
	Section string   `json:"section,omitempty" jsonschema:"enum=routines,enum=hooks" desc:"Section is the section Hook is shown in."`
	Run     string   `json:"run,omitempty"`
	Gaps    bool     `json:"gaps,omitempty" desc:"Gaps is true, with show-run, when it's about its gaps: show its window\non them."`
	Stream  string   `json:"stream,omitempty" desc:"Stream is the stream it's about."`
	Remote  string   `json:"remote,omitempty" desc:"Remote is the remote it's about, or the one it comes from."`
	Review  bool     `json:"review,omitempty" desc:"Review is true, with show-run, when it's about neither a run nor gaps:\nshow its window on its review."`
	Command []string "json:\"command,omitempty\" desc:\"Command shows the same in a terminal, for a frontend with no window of\\nits own: the CLI's arguments after its executable (`runs show <run>`,\\n`automations trust <name> --resume`, `automations show <name>`,\\n`streams show <stream>`).\""
}

func (t Target) Aimed(otherwise string) Target {
	switch {
	case t.URL != "":
		t.Action = "open-url"
	case t.Hook != "" || t.Run != "":
		t.Action = "show-run"
		t.Review = t.Hook != "" && t.Run == "" && !t.Gaps
		switch {
		case t.Run != "":
			t.Command = []string{"runs", "show", t.Run}
		case t.Review:
			t.Command = []string{vocabulary.Tree, "trust", t.Hook, "--resume"}
		default:
			t.Command = []string{vocabulary.Tree, "show", t.Hook}
		}
	case t.Stream != "":
		t.Action = "show-stream"
		t.Command = []string{"streams", "show", t.Stream}
	default:
		t.Action = otherwise
	}
	return t
}

type Reason struct {
	Target
	Text   string `json:"text" desc:"Text is a short headline (\"standup failed\"); Detail the full story (the\nrun's reason), for frontends to show on demand."`
	Detail string `json:"detail,omitempty"`
	Health Health `json:"health" jsonschema:"enum=error,enum=attention" desc:"Health is what it makes the app's health: error, or attention (gaps\nto catch up, notifications to acknowledge)."`
	Failed bool   `json:"failed,omitempty" desc:"Failed is true when it's about a run that didn't succeed (its outcome's\nhealth is error): frontends mark it as a failed run."`
}

type Problem struct {
	Text      string `json:"text" desc:"Text says what's wrong, as a sentence would; Fix the command or step\nthat fixes it, when there is one."`
	Fix       string `json:"fix,omitempty"`
	Untrusted bool   `json:"untrusted,omitempty" desc:"Untrusted is true for its own trust: it isn't trusted (yet, or since it\nchanged), which turning it on fixes."`
	Stream    string `json:"stream,omitempty" desc:"Stream is the stream it's about, when it's the stream it listens to that\nhas it (Text then says it of the stream): everything on that stream\nhas it, so run status gives it one reason, about the\nstream."`
}

type Waiting struct {
	ID    string "json:\"id\" desc:\"ID is the notification's (`notifications ack <id>`).\""
	Title string `json:"title"`
}

type Shown struct {
	Section      string `json:"section" jsonschema:"enum=routines,enum=hooks" desc:"Section is which of the two it is shown as: one for what runs on a\nschedule, or by hand, the other for what runs on a stream's events.\nSectionTitle names it (\"Routine\", \"Hook\"), and Icon is what it's\nshown with: routine (a clock) or hook (a bolt)."`
	SectionTitle string `json:"sectionTitle"`
	Noun         string `json:"noun" desc:"Noun is its kind in a sentence (\"routine\", \"hook\")."`
	Icon         string `json:"icon" jsonschema:"enum=routine,enum=hook"`
}

type Entry struct {
	Name string `json:"name"`
	Shown
	Enabled       bool        `json:"enabled"`
	Problems      []Problem   `json:"problems,omitempty" desc:"Problems are why it can't run, or what would fail when it runs (its\nfile or settings broken, it or what it depends on not trusted, a\nsign-in missing, its stream failing, ...): current state, gone as\nsoon as each is fixed."`
	Stream        string      `json:"stream,omitempty" desc:"Stream is the stream it listens to (on events)."`
	TurnOn        bool        `json:"turnOn,omitempty" desc:"TurnOn is true when all that keeps it from running is that it, or what\nit depends on, isn't trusted: turning it on fixes it, setup lists it,\nand it's no reason of its own (setup's reason covers it)."`
	HealthResetAt *time.Time  `json:"healthResetAt,omitempty" desc:"HealthResetAt is when the scheduler last found that a permission it\nneeds changed (its state, or which ones it needs): a run that started\nbefore then no longer counts toward its health, which is none until it\nruns again. Its runs stay in history as they were."`
	NextRunAt     *time.Time  `json:"nextRunAt,omitempty" desc:"NextRunAt is the next occurrence the scheduler will handle (enabled and\nscheduled only). The scheduler moves it forward as soon as it picks an occurrence\nup, so one more than SchedulerGrace in the past means it didn't."`
	LastRun       *Run        `json:"lastRun,omitempty" desc:"LastRun is its latest run."`
	Gaps          int         `json:"gaps,omitempty" desc:"Gaps is how many gaps it has (each-run stands-alone), and OldestGap\nthe oldest of them. A health reset doesn't clear them. GapsText says\nthem in words, with the count (\"1000+ runs to catch up, the oldest …\")."`
	GapsText      string      `json:"gapsText,omitempty"`
	OldestGap     *Gap        `json:"oldestGap,omitempty"`
	CatchingUp    *CatchingUp "json:\"catchingUp,omitempty\" desc:\"CatchingUp is its catch-up while one runs (`catch-up`); absent\\notherwise.\""
	Health        Health      `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its own verdict: error when it makes the app's\nhealth error; attention when nothing is wrong but it has gaps; ok\nwhile it's enabled and fine; none while it's paused or, after a\nhealth reset (with no gaps), until it runs again."`
	Summary       string      `json:"summary,omitempty" desc:"Summary is its state in a few words (\"Next: tomorrow 09:20\", \"standup\nfailed\", \"Paused\"), for frontends to show as is."`
	Target        Target      `json:"target" desc:"Target is what choosing its row shows: its window, on its review."`
	Running       bool        `json:"running,omitempty" desc:"Running is true while a run of it is going (not stuck): frontends\npulse its dot."`
}

func (r Entry) After(was Entry, keepGaps, catchingUp bool, now time.Time) Entry {
	r.LastRun, r.HealthResetAt, r.CatchingUp = was.LastRun, was.HealthResetAt, nil
	if c := was.CatchingUp; c != nil && (catchingUp || c.StartedAt.After(now)) {
		r.CatchingUp = c
	}
	if keepGaps {
		r.Gaps, r.OldestGap = was.Gaps, was.OldestGap
	}
	r.settle(now)
	return r
}

func (r *Entry) settle(now time.Time) {
	if r.LastRun != nil {
		r.LastRun.Health = r.LastRun.Outcome.Health()
	}
	r.Health, r.Summary = entryState(*r, now)
	r.GapsText = gapsText(*r)
	if r.CatchingUp != nil {
		r.CatchingUp.said()
	}
	r.Running = running(*r, now)
	r.Target = Target{Hook: r.Name, Section: r.Section}.Aimed("")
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
