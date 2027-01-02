package runstatus

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/invopop/jsonschema"

	"github.com/BorysSerbyn/autonomator/core/internal/icons"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const SchemaVersion = 5

type Health string

const (
	HealthOK        Health = "ok"
	HealthError     Health = "error"
	HealthAttention Health = "attention"
	HealthNone      Health = "none"
)

var healthsByWorst = []Health{"", HealthNone, HealthOK, HealthAttention, HealthError}

func Worse(a, b Health) Health {
	return healthsByWorst[max(0, slices.Index(healthsByWorst, a), slices.Index(healthsByWorst, b))]
}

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
	SchemaVersion int            `json:"schemaVersion"`
	ValidUntil    *time.Time     `json:"validUntil,omitempty" desc:"ValidUntil is the daemon's heartbeat: the status holds until then.\nPast it (or absent), the core isn't responding."`
	Pages         []product.Page `json:"pages,omitzero" desc:"Pages are the ones the app adds to the window that are there now, as\npaths lists them. Absent when there's no telling: whatever is shown stays."`
	Nodes         []Node         `json:"nodes" desc:"Nodes are the tree: the one asked about first (core, the app, unless\na head is named), then with any other detail than minimum every node below it,\neach once. Each has its status and a summary; with all, graph, loops or evaluators also its own\nproblems and those below it that reach it."`
	Graph         *Graph         `json:"graph,omitempty" desc:"Graph is how to draw Nodes, with detail graph, main-loop, loops, evaluators or automations: each node's Drawn\nis its place in it."`
}

type Graph struct {
	Width    float64       `json:"width" desc:"Width and Height are the drawing's size, in points at zoom 1, from 0,0:\nevery node's icon and every edge lies inside them."`
	Height   float64       `json:"height"`
	IconSize float64       `json:"iconSize" desc:"IconSize is the width and height of each node's icon, centred on its X\nand Y: its edges start and end on the circle that size around it."`
	Views    []GraphView   `json:"views" desc:"Views are the drawings there are, to switch between: this one, and what\nelse the same nodes can be drawn as. Only the first while dev mode (app.dev-mode)\nis off: no switch then, and one that shows another goes back to it. None\nwhile the daemon doesn't say, so whatever is shown stays."`
	Legend   []LegendGroup `json:"legend" desc:"Legend is each group a node below the head is in, once, in the graph's\norder of groups, hidden ones included. None with detail evaluators. Of a remote's tree, only the\nremote and its automations are in one. With detail loops, only the groups\nof things that would be drawn."`
	Loops    *Loops        `json:"loops,omitempty" desc:"Loops is the rest of the drawing, with detail loops: what tends the\nnodes and closes their loops, drawn around them."`
	Followed *Followed     `json:"followed,omitempty" desc:"Followed is the whole drawing, with detail evaluators: how one of the things that's followed is worked out, or all of\nthem. Nodes then has only the first."`
	MainLoop *MainLoop     `json:"mainLoop,omitempty" desc:"MainLoop is the whole drawing, with detail main-loop: how the app works,\nas one loop, in two views. It depends only on\nthe room it's drawn for: there are no Nodes then, and no ValidUntil."`
	Nothing  string        `json:"nothing,omitempty" desc:"Nothing says why there's nothing in the drawing, when there isn't, to\nshow in its place."`
}

type GraphView struct {
	GraphKind
	Detail        Detail `json:"detail" jsonschema:"enum=graph,enum=main-loop,enum=loops,enum=evaluators,enum=automations" desc:"Detail is what status takes in --detail for it."`
	DrawnForARoom bool   `json:"drawnForARoom,omitempty" desc:"DrawnForARoom is true when its drawing is made for the room it's shown in:\nstatus takes that as --width and --height, or with --questions as it changes."`
}

type Loops struct {
	ElementSize float64     `json:"elementSize" desc:"ElementSize is the width and height of the circle an element's icon is\nin, centred on its X and Y; You's icon is that size too, without the\ncircle. A node's circle is the graph's IconSize, its icon inside it."`
	TextSize    float64     `json:"textSize" desc:"TextSize is the font size the words are laid out for, and LineHeight how\nfar each line's middle is below the one before."`
	LineHeight  float64     `json:"lineHeight"`
	NameSize    float64     `json:"nameSize" desc:"NameSize is the font size of the nodes' names, in bold."`
	Outside     []Outside   `json:"outside" desc:"Outside are the lines that stand for the world outside the app, one under\neach row of loops."`
	Each        []Loop      `json:"each" desc:"Each is every loop drawn, row by row from the left."`
	Key         []GraphKind `json:"key" desc:"Key names the marks, to show beside the legend."`
}

type Outside struct {
	X     float64 `json:"x" desc:"X and Y are the line's left end; it runs Width to the right. Below it is\nthe outside, Depth deep."`
	Y     float64 `json:"y"`
	Width float64 `json:"width"`
	Depth float64 `json:"depth"`
	Words Words   `json:"words"`
	Hatch float64 `json:"hatch" desc:"Hatch is the X the outside is hatched from, past its words."`
}

type Loop struct {
	Things   []string `json:"things" desc:"Things are the keys of the nodes in it: one, or those that are tended\nalike, inside Frame."`
	Group    string   `json:"group,omitempty" desc:"Group is the Word of its things' legend entry, as in their Drawn."`
	Frame    *Frame   `json:"frame,omitempty"`
	Open     bool     `json:"open,omitempty" desc:"Open is true for a loop that doesn't close: something senses its things,\nand neither an actuator nor a verdict of theirs answers. The circles of\nits nodes, its elements and its End are drawn heavy, as its Heavy lines\nare."`
	Elements []Drawn  `json:"elements,omitempty" desc:"Elements are what tends each of its things."`
	You      *Drawn   `json:"you,omitempty" desc:"You is me, who closes it: its things judge themselves, and the status\ntells me what's wrong."`
	End      *End     `json:"end,omitempty" desc:"End is where an open loop ends, in mid-air."`
	Lines    []Line   `json:"lines,omitempty" desc:"Lines are its own and those that go from it to other loops, drawn under\nevery node and element."`
}

type Frame struct {
	X      float64 `json:"x" desc:"X and Y are its top left corner."`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Radius float64 `json:"radius" desc:"Radius is its corners'."`
}

type End struct {
	X     float64 `json:"x" desc:"X and Y are the centre of a small empty circle, Size wide, at the end of\nthe line."`
	Y     float64 `json:"y"`
	Size  float64 `json:"size"`
	Words Words   `json:"words" desc:"Words say why it ends there, in bold."`
}

type Words struct {
	Lines []string `json:"lines" desc:"Lines are what to write, already broken into lines, the first centred on\nX with its middle at Y, the rest a line height below each other."`
	X     float64  `json:"x"`
	Y     float64  `json:"y"`
	Icon  *Icon    `json:"icon,omitempty" desc:"Icon goes with them, centred on its own X and Y."`
}

type Icon struct {
	Name string  `json:"name" jsonschema:"enum=home,enum=clock,enum=bolt,enum=wave,enum=key,enum=plug,enum=lock,enum=window,enum=server,enum=wrench,enum=circle,enum=arrow" desc:"Name names its symbol, as a node's icon does. With what triggers an\nelement: the clock, a stream (wave) or a change to a thing (arrow)."`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Size float64 `json:"size" desc:"Size is its width and height."`
}

type Line struct {
	Points []LinePoint `json:"points" desc:"Points are its route: where it starts, and where each stretch of it ends."`
	To     string      `json:"to,omitempty" desc:"To is the first of another loop's Things, for a line that goes there: a\nchange to a thing here wakes an element there, or a sensor here writes\nwhat it finds onto the things there."`
	Arrow  bool        `json:"arrow,omitempty" desc:"Arrow is true when it ends in a head: it wakes what it points at, tells\nme, or crosses the outside's line. Without one it only says that the\nelement belongs to the thing."`
	Heavy  bool        `json:"heavy,omitempty" desc:"Heavy is true for a line that goes round an open loop."`
	Dotted bool        `json:"dotted,omitempty" desc:"Dotted is true for the line that isn't there: from an open end down to\nthe outside it never reaches."`
}

type LinePoint struct {
	Point
	Bend []Point `json:"bend,omitempty" desc:"Bend are the two control points of the cubic Bézier curve that ends here;\nabsent where the line comes straight."`
}

type LegendGroup struct {
	GraphKind
	Word  string `json:"word" desc:"Word names the group as status takes it in --hide and --show."`
	Shown bool   `json:"shown" desc:"Shown is false while the group is hidden: its nodes aren't drawn, and\non the graph what they lead to hangs from what leads to them; a hidden remote takes\nits automations with it."`
}

type GraphKind struct {
	Icon  string `json:"icon" desc:"Icon names the symbol it's drawn as; each frontend maps it, one to\none, to a symbol of its own."`
	Title string `json:"title" desc:"Title names it: a node's kind (\"Routine\", \"Sign-in\"), a legend's\ngroup (\"Automation\", \"Shared\"), an element's (\"Sensor\"), or a view of\nthe graph."`
}

func (GraphKind) JSONSchemaExtend(s *jsonschema.Schema) { icons.OnlyNamed(s, "icon") }

type Drawn struct {
	Key string `json:"key" desc:"Key names it among all that's drawn: a node's is the node's own."`
	GraphKind
	X       float64 `json:"x" desc:"X and Y are its icon's centre."`
	Y       float64 `json:"y"`
	Label   string  `json:"label" desc:"Label and Summary identify it where it's pointed at: a node by its kind\nand name (\"Sign-in · google\"), and its Summary; an element of a loop by\nits kind and what it does (\"Sensor · check it\"), and what wakes it\n(\"Woken every 1 min\")."`
	Summary string  `json:"summary"`
	Name    *Words  `json:"name,omitempty" desc:"Name is what's written by it, with detail loops: a node's name, or what\nan element does, shortened to the room it has there."`
	Wake    *Words  `json:"wake,omitempty" desc:"Wake is what wakes an element, written under its Name; absent when a line\nsays it."`
	Group   string  `json:"group,omitempty" desc:"Group is the Word of a node's legend entry; absent for the head, which\nhas none."`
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
	DetailMinimum     Detail = "minimum"
	DetailTree        Detail = "tree"
	DetailAll         Detail = "all"
	DetailGraph       Detail = "graph"
	DetailLoops       Detail = "loops"
	DetailEvaluators  Detail = "evaluators"
	DetailAutomations Detail = "automations"
	DetailMainLoop    Detail = "main-loop"
)

var Details = []Detail{DetailMinimum, DetailTree, DetailAll, DetailGraph, DetailLoops, DetailEvaluators, DetailAutomations, DetailMainLoop}

func (d Detail) Drawn() bool {
	return d == DetailGraph || d == DetailLoops || d.DrawnForARoom()
}

func (d Detail) DrawnForARoom() bool {
	return d == DetailEvaluators || d == DetailAutomations || d == DetailMainLoop
}

func (d Detail) ShowsHowItWorks() bool { return d == DetailLoops || d == DetailEvaluators }

type NodeStatus struct {
	Health Health `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is the worst of what it passes up, itself and below (error, or\nattention while nothing is wrong but something waits for me); ok while\nit's on and fine; none while it's off: an automation paused, or nothing\non below what has automations below it."`
	Idling bool   `json:"idling" desc:"Idling is true while it and everything below it are idle: false while\na run of an automation at or below it is going (not stuck) or queued."`
}

type Node struct {
	Key           string     `json:"key" desc:"Key names it in the tree, unique there: its kind and name\n(\"automation:standup\", \"sign-in:google\"), core for the app, or its\nname alone when it has no kind (\"backend\", \"data folder\")."`
	Name          string     `json:"name"`
	Status        NodeStatus `json:"status" desc:"Status is its verdict combined with the statuses below it."`
	Summary       string     `json:"summary,omitempty" desc:"Summary says its status in a few words, for frontends to show as is:\nthe worst problem at or below it of its colour, else what it says of\nitself (an automation's next run, \"Waiting for events\"), else that it's\nfine, paused or has nothing on."`
	Says          said.Text  `json:"says,omitzero" desc:"Says is what it says of itself while nothing's wrong, as a value, when\nthe core gave it one; frontends read Summary."`
	ProblemsBelow []Reason   `json:"problemsBelow,omitempty" desc:"ProblemsBelow are the problems that reach it from the nodes below it,\neach naming its node, with detail all: with its own, what makes its\nhealth."`
	Problems      []Reason   `json:"problems,omitempty" desc:"Problems are its own, each with its fix."`
	Below         []string   `json:"below,omitempty" desc:"Below are the keys of the nodes directly below it."`
	TendedBy      []Element  `json:"tendedBy,omitempty" desc:"TendedBy are the control loop elements in force that check it or keep it\nas I asked, with detail all asked for once, not followed: what one couldn't do is one of its problems."`
	JudgesItself  bool       `json:"judgesItself,omitempty" desc:"JudgesItself is true for a node that has a verdict of its own, whatever\nit says now, with detail all asked for once, not followed: a gap in it is told here, for me to close.\nFalse for one that never judges, so it's never wrong by itself."`
	UserDefined   bool       `json:"userDefined,omitempty" desc:"UserDefined is true for a node a file of mine defines (an automation,\na plugin, a remote, or a stream or app I installed), false for any other: a stream the app\nhas built in has it false."`
	Target        Target     `json:"target" desc:"Target is what choosing it shows."`
	Drawn         *Drawn     `json:"drawn,omitempty" desc:"Drawn is where and how it's drawn, with detail graph, loops or evaluators;\nabsent while its group is hidden, for what else than automations is below a\nremote, and with loops for a thing no loop is about. With evaluators it's\nwhere its status is, and only what's below a remote has none."`
}

type ElementKind string

const (
	Sensor     ElementKind = "sensor"
	Controller ElementKind = "controller"
	Actuator   ElementKind = "actuator"
)

type Element struct {
	Kind    ElementKind `json:"kind" jsonschema:"enum=sensor,enum=controller,enum=actuator" desc:"Kind is its part in the loop: a sensor reads how things are outside, a\ncontroller works in what the app holds, an actuator changes the outside."`
	Name    string      `json:"name" desc:"Name is what it does (\"check the sign-in google\"), unique among all\nelements."`
	Short   string      `json:"short" desc:"Short is what it does, said on its thing (\"check it\"): the same on each\nthing tended alike."`
	WokenBy Waker       `json:"wokenBy"`
}

type Waker struct {
	Schedule string   `json:"schedule,omitempty" desc:"Schedule, Stream, Thing and Answers are what wakes it, each that's\nset: the clock, on this schedule (\"@every 1m0s\"); an event of this\nstream; a change to the thing with this key, which can be its own; and a\nnew answer from one of these things, by key, to what should exist."`
	Stream   string   `json:"stream,omitempty"`
	Thing    string   `json:"thing,omitempty"`
	Answers  []string `json:"answers,omitempty"`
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
	Description string      `json:"description,omitempty" desc:"Description is what its file says it is."`
	Destination string      `json:"destination,omitempty" desc:"Destination and Command are how it's reached: the ssh destination, and\nits core's command there."`
	Command     string      `json:"command,omitempty"`
	App         string      `json:"app,omitempty" desc:"App is its app's name when it's another app built on the same engine."`
	Version     string      `json:"version,omitempty" desc:"Version is its core's, as it last said."`
	State       RemoteState `json:"state" jsonschema:"enum=connected,enum=unreachable,enum=incompatible,enum=unknown" desc:"State is how its session stands: unknown until the daemon has tried it."`
	Since       time.Time   `json:"since,omitzero" desc:"Since is when it got to State."`
	Problems    []Reason    `json:"problems,omitempty" desc:"Problems are what's wrong with it and with what's on it, as status lists\nthem for it, each with its fix."`
	StateText   string      `json:"stateText,omitempty" desc:"StateText says State, its version (after App, if any) and since when, in words\n(\"connected · 6.6.0 · since Today at 09:20\")."`
}

func (r Remote) Down() bool { return r.State == RemoteUnreachable || r.State == RemoteIncompatible }

type Target struct {
	Action  string `json:"action" jsonschema:"enum=open-url,enum=show-run,enum=show-stream,enum=show-updates,enum=show-setup,enum=show-notifications,enum=show-remotes,enum=show-page,enum=show-app" desc:"Action is what choosing it shows, worked out by the core: open-url\n(open URL with the system's default handler), show-run (Hook's\nwindow, on Run if there's one, on its gaps with Gaps), show-stream\n(Stream's window), show-updates (the app's updates), show-setup\n(setup), show-notifications (the notifications waiting for me to\nacknowledge them), show-remotes (Remote, among the remotes, with\nits problems), show-page (Page) or show-app (the\napp). show-updates, show-setup, show-page and show-app are this app's own pages: a problem or a thing on a remote gives show-remotes\ninstead. Frontends map it one to one."`
	URL     string `json:"url,omitempty" desc:"URL, for open-url: an http or https link."`
	Hook    string "json:\"routine,omitempty\" desc:\"Hook and Run (a history ID, as `runs show` takes it) are what it's about.\""
	Section string `json:"section,omitempty" jsonschema:"enum=routines,enum=hooks" desc:"Section is the section Hook is shown in."`
	Run     string `json:"run,omitempty"`
	Gaps    bool   `json:"gaps,omitempty" desc:"Gaps is true, with show-run, when it's about its gaps: show its window\non them."`
	Stream  string `json:"stream,omitempty" desc:"Stream is the stream it's about."`
	Remote  string `json:"remote,omitempty" desc:"Remote is the remote it's about, or the one it comes from."`
	Review  bool   `json:"review,omitempty" desc:"Review is true, with show-run, when it's about neither a run nor gaps:\nshow its window on its review."`
	Page    string `json:"page,omitempty" desc:"Page is, with show-page, the ID of the page to show, one of those that\npaths lists: a page this app adds."`
}

var Actions = []string{"open-url", "show-run", "show-stream", "show-updates", "show-setup", "show-notifications", "show-remotes", "show-page", "show-app"}

func (t Target) Complete() bool {
	switch t.Action {
	case "open-url":
		return t.URL != ""
	case "show-run":
		return t.Hook != ""
	case "show-stream":
		return t.Stream != ""
	case "show-page":
		return t.Page != ""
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
	Text      string `json:"text" desc:"Text says what's wrong (\"standup failed\", \"the app mail isn't installed\");\nFix how to fix it, when there's a fix, for frontends to show on demand."`
	Fix       string `json:"fix,omitempty"`
	Health    Health `json:"health" jsonschema:"enum=error,enum=attention" desc:"Health is its severity: error, or attention (gaps to catch up,\nnotifications to acknowledge)."`
	Setup     bool   `json:"setup,omitempty" desc:"Setup is true for a one-time step only I can take (trust it, sign in,\nallow a permission), which setup lists."`
	Quiet     bool   `json:"quiet,omitempty" desc:"Quiet is true for a problem that's only shown: no notification tells of it."`
	Node      string `json:"node,omitempty" desc:"Node is the key of the node in the status tree it's a problem of."`
	StoppedBy string `json:"stoppedBy,omitempty" desc:"StoppedBy is the key of the node whose problem stopped what this one is\nof, when that's why: it's told there, once for everything it stopped."`
	Failed    *Run   `json:"-"`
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
}

type Whose struct {
	Own    bool   `json:"own,omitempty"`
	Remote string `json:"remote,omitempty"`
}

func (w Whose) Includes(remote string) bool {
	return w.Remote == remote || w.Remote == "" && !w.Own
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
	Health    Health     `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is its node's in the tree, as status gives it: the worst of what it\npasses up, its problems, its runs' and those of what it needs; ok while\nit's enabled and fine; none while I paused it, its setup problems' while\nit's never been started (error while the app has paused it, past its\nrate)."`
	Summary   string     `json:"summary,omitempty" desc:"Summary is its node's in the tree: its state in a few words (\"Next:\ntomorrow 09:20\", \"standup failed\", \"Paused\"), for frontends to show\nas is."`
	Target    Target     `json:"target" desc:"Target is what choosing its row shows: its window, on its review."`
	Running   bool       `json:"running,omitempty" desc:"Running is true while a run of it is going (not stuck): frontends\npulse its dot."`
}

func ByWhatMatters(a, b Entry) int {
	return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Remote, b.Remote), cmp.Compare(a.Name, b.Name))
}

func rank(e Entry) int {
	switch {
	case e.Running:
		return 0
	case e.Health == HealthError, e.Health == HealthAttention:
		return 1
	}
	return 2
}

type Run struct {
	ID           string     "json:\"id,omitempty\" desc:\"ID is the run's history ID, \\\"<name>/<started>\\\" (as `runs show` takes it),\\ne.g. \\\"standup/2026-11-19T172022Z\\\" (its start in UTC).\""
	Hook         string     `json:"routine,omitempty"`
	Origin       string     `json:"origin,omitempty" desc:"Origin is what started the run: \"schedule\", \"manual\", \"backfill\" (a\ncatch-up of one on a schedule, as of its occurrence's time) or\n\"event\" (one on events)."`
	OccurrenceID string     `json:"occurrenceId,omitempty" desc:"OccurrenceID identifies the occurrence, e.g. \"schedule:2026-11-19T09:20:00\"."`
	For          *time.Time `json:"for,omitempty" desc:"For is the time the run is for: the time on its schedule, the occurrence a\ncatch-up ran, or the start of a manual run. Its inputs (today, since) follow it."`
	Occurrence   string     `json:"occurrence,omitempty" desc:"Occurrence is the one time it was due that the run is about: its\nFor (occurrence.Key) on a schedule, or its event (<stream>:<event ID>,\nits batch's latest) on events. For one of the app's own hooks it's the\nrequest the run acted on, if there was one."`
	Extra        string     `json:"extra,omitempty" desc:"Extra is what it was run by hand with, for that run alone: a prompt's\nextra instructions, or a program's extra arguments."`
	Dismissed    bool       `json:"dismissed,omitempty" desc:"Dismissed is true, when it's shown, for a run whose occurrence I\ndismissed; never kept."`
	SessionID    string     `json:"sessionId,omitempty" desc:"SessionID is the run's saved agent CLI session (prompts with\nsession: save): set when the run starts if the app picks its ID, when\nit ends if the CLI does (Backend says which CLI resumes it)."`
	Backend      string     `json:"backend,omitempty" desc:"Backend is the provider running it, or that ran it, by its name, once it got as far as the model."`
	Folder       string     `json:"folder,omitempty" desc:"Folder is the folder the run worked in (where its session resumes\nfrom), unless it was an empty temporary one."`
	StartedAt    time.Time  `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
	Deadline     *time.Time `json:"deadline,omitempty" desc:"Deadline is when a running run is stopped (its timeout)."`
	QueuedAt     *time.Time `json:"queuedAt,omitempty" desc:"QueuedAt is when the run started waiting for its turn, if it had to."`
	Outcome      Outcome    `json:"outcome" jsonschema:"enum=success,enum=failed,enum=skipped,enum=missed,enum=needs-reauth,enum=running,enum=queued,enum=stopped" desc:"Outcome and Reason are the run's result. While it's queued, Reason says\nwhat it waits for; while it runs, that its file was edited or deleted\nsince it started."`
	Reason       string     `json:"reason,omitempty"`
	ReasonSays   said.Text  `json:"reasonSays,omitzero" desc:"ReasonSays is Reason as a value (its kind and what it's about), when the\ncore gave it one; frontends read Reason."`
	StoppedBy    string     `json:"stoppedBy,omitempty" desc:"StoppedBy is the key of the node whose problem stopped the run partway\n(a sign-in), when it wasn't one of its own."`
	Health       Health     `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=none" desc:"Health is its outcome's: error for one that didn't succeed (failed,\nneeded a sign-in, missed, skipped), ok otherwise; frontends colour by it\nalone."`
}

func (r Run) Ended() bool { return r.Outcome != OutcomeRunning && r.Outcome != OutcomeQueued }

func (r Run) Began() bool {
	return r.Outcome != OutcomeQueued && (r.Outcome != OutcomeRunning || r.Deadline != nil)
}

func (r Run) WhileRunning(what string) string {
	if r.Outcome != OutcomeRunning || r.Reason == "" {
		return what
	}
	return what + ", " + r.Reason
}
