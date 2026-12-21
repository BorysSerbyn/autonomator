package runstatus

import (
	"slices"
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

type CaughtUp struct {
	CatchingUp
	Stopped bool "json:\"stopped,omitempty\" desc:\"Stopped is true for one stopped before it ran all it took (`stop`).\""
}

type Updated struct {
	Tag       string    `json:"tag" desc:"Tag is the release it installed."`
	At        time.Time `json:"at" desc:"At is when it finished."`
	Automatic bool      `json:"automatic,omitempty" desc:"Automatic is true for one the daemon started by itself (update.auto)."`
	Text      string    `json:"text" desc:"Text says it in words (\"Autonomator updated to 2.1.0\")."`
}

type Status struct {
	SchemaVersion           int        `json:"schemaVersion"`
	UpdatedAt               time.Time  `json:"updatedAt"`
	ValidUntil              *time.Time `json:"validUntil,omitempty" desc:"ValidUntil is the daemon's heartbeat: the status holds until then.\nPast it (or absent), the core isn't responding."`
	Health                  Health     `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is the status of what was asked about, the app unless a head\nis named: the worst of what it passes up, itself and below. For the app,\nits own problems, the automations that are on (or the app paused past\ntheir rate) and the remotes (error, or attention while nothing is wrong\nbut something waits for me: a notification to acknowledge, gaps to catch\nup); ok while it's on and fine; none while it's off: nothing is on, or\nthe head is paused."`
	Setup                   int        "json:\"setup,omitempty\" desc:\"Setup is how many of the problems are setup's (`setup`\\nlists them); none when setup is done.\""
	PendingAcknowledgements int        `json:"pendingAcknowledgements,omitempty" desc:"PendingAcknowledgements is how many notifications wait for me to\nacknowledge them; any makes health attention, unless something makes\nit error."`
	Open                    Target     `json:"open" desc:"Open is what opening the app shows: setup while a setup problem is open\n(show-setup), else the app's main window (show-app)."`
	Busy                    bool       `json:"busy" desc:"Busy is true while what was asked about isn't idling: a run of an\nautomation at or below it is going (not stuck past MaxRunDuration) or\nqueued: frontends show activity from it."`
	Paused                  bool       `json:"paused,omitempty" desc:"Paused is true when what was asked about is paused (a routine or hook,\nby me or past its rate): its none is its pause, not\nthat nothing below it is on."`
	Summary                 string     `json:"summary,omitempty" desc:"Summary is the state in a few words: its worst problem, or (\"All good\") when it has none."`
	Entries                 []Entry    `json:"routines" desc:"Entries are everything that runs, here and on the remotes, in the\norder of what matters most: those running, then those with a problem,\nthen the rest, each this core's own first, then by name. Each has its\nlast run, its health and summary; one that listens to a stream has\nStream."`
	Reasons                 []Reason   `json:"reasons,omitempty" desc:"Reasons are the problems of what was asked about and those the nodes\nbelow it pass up, each once however many things it holds up, in words\nfor frontends to show as they are. They are what makes health error or\nattention, but for a head that's paused, which passes them up only in\npart: its health is its status, and its reasons still say its branch."`
	Remotes                 []Remote   `json:"remotes,omitempty"`
	Nodes                   []Node     `json:"nodes,omitempty" desc:"Nodes are the tree: with detail minimum, the one asked about; with\ntree, all or graph, it first, then every node below it, each once: each\nwith its status and a summary, and with all or graph its own problems,\nthose below it that reach it and what below it stops it. With detail graph, a remote that isn't down, and whose group isn't hidden,\nalso has its automations below it, as Entries give them, their names\nqualified; those carry their entry's Health, Problems and Target, and no\nHeld, Notifies, Unmet or UserDefined (a file on the remote defines them)."`
	Updated                 *Updated   `json:"updated,omitempty" desc:"Updated is the update that finished installing in the background while\nthis daemon ran, if one did: what frontends and a notification tell of."`
	Graph                   *Graph     `json:"graph,omitempty" desc:"Graph is how to draw Nodes, with detail graph: each node's Drawn is its\nplace in it."`
}

type Graph struct {
	Width    float64       `json:"width" desc:"Width and Height are the drawing's size, in points at zoom 1, from 0,0:\nevery node's icon and every edge lies inside them."`
	Height   float64       `json:"height"`
	IconSize float64       `json:"iconSize" desc:"IconSize is the width and height of each node's icon, centred on its X\nand Y: its edges start and end on the circle that size around it."`
	Legend   []LegendGroup `json:"legend" desc:"Legend is each group with a node in the tree below the head, once, in\nthe graph's order of groups, hidden ones included."`
}

type LegendGroup struct {
	GraphKind
	Word  string `json:"word" desc:"Word names the group as status takes it in --hide and --show."`
	Shown bool   `json:"shown" desc:"Shown is false while the group is hidden: its nodes aren't drawn, and\nwhat they lead to hangs from what leads to them."`
}

type GraphKind struct {
	Icon  string `json:"icon" jsonschema:"enum=home,enum=clock,enum=bolt,enum=wave,enum=gear,enum=key,enum=plug,enum=lock,enum=window,enum=server,enum=wrench,enum=circle" desc:"Icon names the symbol it's drawn as; each frontend maps it, one to\none, to a symbol of its own."`
	Title string `json:"title" desc:"Title names it: a node's kind (\"Routine\", \"Sign-in\"), or a legend's\ngroup (\"Automation\", \"External\")."`
}

type Drawn struct {
	GraphKind
	X       float64 `json:"x" desc:"X and Y are its icon's centre."`
	Y       float64 `json:"y"`
	Label   string  `json:"label" desc:"Label and Summary identify it where it's pointed at: its kind and name\n(\"Sign-in · google\"), and its state in a few words: an automation's\nor a remote's summary, else its own problem of its colour, else why\nit's that colour (on, off, or from below it, naming what stops it),\nthen its own problem if it has one."`
	Summary string  `json:"summary"`
	Group   string  `json:"group,omitempty" desc:"Group is the Word of its legend's entry; absent for the head, which\nhas none."`
	Opens   *Target `json:"opens,omitempty" desc:"Opens is what clicking it opens: its target, when that's something other\nthan the app's window the graph is drawn in; absent when it opens nothing."`
	Edges   []Edge  `json:"edges,omitempty" desc:"Edges are the lines down to the drawn nodes below it: one to each of\nBelow that's drawn, and for each that isn't (its group hidden), one to\neach drawn node it leads to."`
}

type Edge struct {
	To     string  `json:"to" desc:"To is the key of the node it goes down to."`
	Points []Point `json:"points" desc:"Points are its route: from its start on this node's icon, through each\nbend, to its end on To's."`
}

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type Detail string

const (
	DetailMinimum  Detail = "minimum"
	DetailTree     Detail = "tree"
	DetailLine     Detail = "line"
	DetailProblems Detail = "problems"
	DetailAll      Detail = "all"
	DetailGraph    Detail = "graph"
)

var Details = []Detail{DetailMinimum, DetailTree, DetailLine, DetailProblems, DetailAll, DetailGraph}

func (d Detail) Nodes() bool { return d != DetailLine && d != DetailProblems }

func (d Detail) Rows() bool { return d != DetailMinimum && d != DetailTree }

type NodeStatus struct {
	Health Health `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is the worst of what it passes up, itself and below (error, or\nattention while nothing is wrong but something waits for me); ok while\nit's on and fine; none while it's off: an automation paused, or nothing\non below what has automations below it."`
	Idling bool   `json:"idling" desc:"Idling is true while it and everything below it are idle: false while\na run of an automation at or below it is going (not stuck) or queued."`
}

type Node struct {
	Key           string     `json:"key" desc:"Key names it in the tree, unique there: its kind and name\n(\"automation:standup\", \"sign-in:google\"), core for the app, or its\nname alone when it has no kind (\"backend\", \"data folder\")."`
	Name          string     `json:"name"`
	Health        Health     `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its status: the worst of what it passes up, itself (and its\nruns, for an automation) and below; ok while it's on and fine; none while\nit's off (paused) and passes nothing up. For a remote's automation, added\nwith detail graph, its entry's."`
	Status        NodeStatus `json:"status,omitzero" desc:"Status is its verdict combined with the statuses below it."`
	Summary       string     `json:"summary,omitempty" desc:"Summary says its status in a few words, for frontends to show as is:\nthe worst problem at or below it of its colour, else that it's fine,\npaused or has nothing on."`
	ProblemsBelow []Reason   `json:"problemsBelow,omitempty" desc:"ProblemsBelow are the problems that reach it from the nodes below it,\neach naming its node, with detail all: with its own, what makes its\nhealth."`
	Held          bool       `json:"held,omitempty" desc:"Held is true while a change in it isn't one to tell: while its own\nverdict isn't idling (a run of it is going and not stuck, or queued), or\nthe daemon hasn't gathered everything once since it started."`
	Notifies      bool       `json:"notifies,omitempty" desc:"Notifies is true when its turning red, and its recovering, are told in a\nnotification: a routine, hook or stream, or something one needs."`
	Problems      []Reason   `json:"problems,omitempty" desc:"Problems are its own, each with its fix; for a remote's automation,\nadded with detail graph, its entry's, which include what it needs."`
	Unmet         []string   `json:"unmet,omitempty" desc:"Unmet are the keys of the nodes below it whose problems stop it."`
	Below         []string   `json:"below,omitempty" desc:"Below are the keys of the nodes directly below it."`
	UserDefined   bool       `json:"userDefined,omitempty" desc:"UserDefined is true for a node a file of mine defines (an automation,\nor a stream or app I installed), false for any other: a stream the app\nhas built in has it false."`
	Target        Target     `json:"target" desc:"Target is what choosing it shows."`
	Drawn         *Drawn     `json:"drawn,omitempty" desc:"Drawn is where and how it's drawn, with detail graph; absent while its\ngroup is hidden."`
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

func (t Target) Complete() bool {
	switch t.Action {
	case "open-url":
		return t.URL != ""
	case "show-run":
		return t.Hook != ""
	case "show-stream":
		return t.Stream != ""
	}
	return slices.Contains(Actions, t.Action)
}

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
	Text   string `json:"text" desc:"Text says what's wrong (\"standup failed\", \"the app mail isn't installed\");\nFix how to fix it, when there's a fix, for frontends to show on demand."`
	Fix    string `json:"fix,omitempty"`
	Health Health `json:"health" jsonschema:"enum=error,enum=attention" desc:"Health is its severity: error, or attention (gaps to catch up,\nnotifications to acknowledge)."`
	Setup  bool   `json:"setup,omitempty" desc:"Setup is true for a one-time step only I can take (trust it, sign in,\nallow a permission), which setup lists."`
	Node   string `json:"node,omitempty" desc:"Node is the key of the node in the status tree it's a problem of."`
}

type Shown struct {
	Section      string `json:"section" jsonschema:"enum=routines,enum=hooks" desc:"Section is which of the two it is shown as: one for what runs on a\nschedule, or by hand, the other for what runs on a stream's events.\nSectionTitle names it (\"Routine\", \"Hook\"), and Icon is what it's\nshown with: routine (a clock) or hook (a bolt)."`
	SectionTitle string `json:"sectionTitle"`
	Noun         string `json:"noun" desc:"Noun is its kind in a sentence (\"routine\", \"hook\")."`
	Icon         string `json:"icon" jsonschema:"enum=clock,enum=bolt"`
}

type Ran struct {
	LastRun    *Run        `json:"lastRun,omitempty" desc:"LastRun is its latest run."`
	Gaps       int         `json:"gaps,omitempty" desc:"Gaps is how many gaps it has (each-run stands-alone), and OldestGap\nthe oldest of them."`
	OldestGap  *Gap        `json:"oldestGap,omitempty"`
	CatchingUp *CatchingUp "json:\"catchingUp,omitempty\" desc:\"CatchingUp is its catch-up while one runs (`catch-up`); absent\\notherwise.\""
	CaughtUp   *CaughtUp   `json:"caughtUp,omitempty" desc:"CaughtUp is how its latest catch-up ended, since the daemon started."`
}

type Entry struct {
	Name   string `json:"name"`
	Remote string `json:"remote,omitempty" desc:"Remote is the remote it runs on, as its status last said; absent for this\ncore's own. Its name, and the names in its target and last run, are then\nqualified (<remote>:<name>)."`
	Shown
	Ran
	Enabled   bool       `json:"enabled"`
	Problems  []Reason   `json:"problems,omitempty" desc:"Problems are what's wrong with it and with what it needs (its file or\nsettings broken, it or what it depends on not trusted, a sign-in\nmissing, its stream failing, ...), as a check finds them too: current\nstate, gone as soon as each is fixed. Its runs are LastRun and Gaps."`
	Stream    string     `json:"stream,omitempty" desc:"Stream is the stream it listens to (on events)."`
	NextRunAt *time.Time `json:"nextRunAt,omitempty" desc:"NextRunAt is the next occurrence the daemon will handle (enabled and\nscheduled only)."`
	GapsText  string     `json:"gapsText,omitempty" desc:"GapsText says Gaps in words, with the count (\"1000+ runs to catch\nup, the oldest …\")."`
	Health    Health     `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its status: the worst of what it passes up, its problems,\nits runs' and those of what it needs, only an error counting while its run\nis going or queued; ok while it's enabled and fine; none while I\npaused it, its setup problems' while it's never been started (error while\nthe app has paused it, past its rate)."`
	Summary   string     `json:"summary,omitempty" desc:"Summary is its state in a few words (\"Next: tomorrow 09:20\", \"standup\nfailed\", \"Paused\"), for frontends to show as is."`
	Target    Target     `json:"target" desc:"Target is what choosing its row shows: its window, on its review."`
	Running   bool       `json:"running,omitempty" desc:"Running is true while a run of it is going (not stuck): frontends\npulse its dot."`
}

type Run struct {
	ID           string     "json:\"id,omitempty\" desc:\"ID is the run's history ID, \\\"<name>/<started>\\\" (as `runs show` takes it),\\ne.g. \\\"standup/2026-11-19T172022Z\\\" (its start in UTC).\""
	Hook         string     `json:"routine,omitempty"`
	Origin       string     `json:"origin,omitempty" desc:"Origin is what started the run: \"schedule\", \"manual\", \"backfill\" (a\ncatch-up of one on a schedule, as of its occurrence's time) or\n\"event\" (one on events)."`
	OccurrenceID string     `json:"occurrenceId,omitempty" desc:"OccurrenceID identifies the occurrence, e.g. \"schedule:2026-11-19T09:20:00\"."`
	For          *time.Time `json:"for,omitempty" desc:"For is the time the run is for: the time on its schedule, the occurrence a\ncatch-up ran, or the start of a manual run. Its inputs (today, since) follow it."`
	Occurrence   string     `json:"occurrence,omitempty" desc:"Occurrence is the one time it was due that the run is about: its\nFor (occurrence.Key) on a schedule, or its event (<stream>:<event ID>,\nits batch's latest) on events."`
	Extra        string     `json:"extra,omitempty" desc:"Extra is what it was run by hand with, for that run alone: a prompt's\nextra instructions, or a program's extra arguments."`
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
