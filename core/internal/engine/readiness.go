package engine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type readiness struct {
	Config RunConfig
	Tools  []mcp.Tool

	node      *automation
	def       *automationDefinition
	wrong     *problem.Problem
	tree      *statustree.Tree
	found     []problem.Problem
	untrusted []problem.Problem
	blocked   []problem.Problem
	lacks     error
}

func (rd readiness) Problems() []problem.Problem { return problem.Errors(rd.found) }

func (rd readiness) Err() error {
	if ps := rd.Problems(); len(ps) > 0 {
		return ps[0].Err()
	}
	return nil
}

func (rd readiness) broken() bool { return rd.wrong != nil }

func (rd readiness) runs() bool {
	return len(rd.untrusted) == 0 && len(rd.blocked) == 0 && rd.lacks == nil
}

func (rd readiness) standing() occurrence.Standing {
	switch {
	case !rd.node.enabled() || rd.broken():
		return occurrence.Off
	case rd.runs():
		return occurrence.Ready
	case rd.Config.Schedule != "" && (len(rd.blocked) > 0 || rd.lacks != nil):
		return occurrence.Held
	}
	return occurrence.Off
}

func (rd readiness) off() (why string) {
	n := rd.node
	switch {
	case !hasFile(n):
		return "it was deleted"
	case rd.broken():
		return "its file stopped loading"
	case !n.enabled():
		return "it was paused"
	case n.streamPaused():
		return "its stream was paused"
	case len(rd.untrusted) > 0:
		return "it, or something it needs, lost its trust"
	}
	return ""
}

func (n *automation) itsHooks() []Hook { return append([]Hook{n.automator}, n.tending.itsHooks()...) }

func (n *automation) standing() occurrence.Standing {
	if !n.enabled() || n.streamPaused() {
		return occurrence.Off
	}
	return n.assess().standing()
}

func (g *graph) assess(name string) (readiness, error) {
	n, err := g.automationNamed(name)
	if err != nil {
		return readiness{}, err
	}
	return n.assess(), nil
}

func (n *automation) assess() readiness { return n.assessIn(statustree.NewTree(time.Now())) }

func (n *automation) assessIn(t *statustree.Tree) readiness {
	def := n.shown()
	rd := readiness{node: n, def: def, wrong: n.wrongIn(def), tree: t, lacks: n.g.needsTakenIn(n)}
	if def != nil {
		rd.Config = def.Config
	}
	own := append(n.ownProblems(), t.Combined(n)...)
	below := n.Below()
	rd.found = append(slices.Clone(own), t.Reaching(below...)...)
	for i := range rd.found {
		if rd.found[i].On == nil {
			rd.found[i].On = n
		}
	}
	for _, p := range problem.Errors(own) {
		if p.Setup {
			rd.untrusted = append(rd.untrusted, p)
		} else {
			rd.blocked = append(rd.blocked, p)
		}
	}
	rd.untrusted = append(rd.untrusted, untrustedIn(needsBelow(n))...)
	for _, p := range t.Unmet(below) {
		named := func(s problem.Problem) bool { return s.On == p.On }
		if p.On.(Dependency).outcome() == "" && !slices.ContainsFunc(rd.untrusted, named) && !slices.ContainsFunc(rd.blocked, named) {
			rd.blocked = append(rd.blocked, p)
		}
	}
	return rd
}

func (n *automation) present() bool { return hasFile(n) || n.gone() }

func (n *automation) gone() bool { return !hasFile(n) && len(n.going()) > 0 }

func (n *automation) going() map[string]*automationDefinition {
	if m := n.inFlight.Load(); m != nil {
		return *m
	}
	return nil
}

func (n *automation) started(id string, with *automationDefinition) {
	now := map[string]*automationDefinition{id: with}
	maps.Copy(now, n.going())
	n.inFlight.Store(&now)
}

func (n *automation) finished(id string) {
	now := maps.Clone(n.going())
	delete(now, id)
	n.inFlight.Store(&now)
}

func (n *automation) shown() *automationDefinition {
	if !n.gone() {
		return n.definition.Load()
	}
	going := n.going()
	return going[slices.Max(slices.Collect(maps.Keys(going)))]
}

func (n *automation) take(x Definition, why *unloaded) {
	def, _ := x.(*automationDefinition)
	if x != nil || why != nil {
		n.startsPaused()
	}
	if def != nil {
		def = n.settled(def)
		if onPings(def.On) {
			n.heardPings.Store(new(true))
		}
	}
	n.installedWith.take(def, why)
}

func (n *automation) written() {
	if n.FromFile.written(); !hasFile(n) {
		n.paused.Store(&pause{})
	}
}

func (n *automation) startsPaused() {
	if n.saved() == nil {
		n.paused.Store(&pause{})
	}
	n.here.Store(new(true))
}

func (n *automation) settle() {
	if def := n.definition.Load(); def != nil {
		n.take(def, nil)
	}
}

func (n *automation) section() string {
	if def := n.shown(); def != nil {
		return def.Section()
	}
	return n.store.section()
}

func (n *automation) wrongIn(def *automationDefinition) *problem.Problem {
	if def == nil {
		p := n.notLoading(false)
		p.What = said.T(n.name+" ", p.What)
		if n.present() {
			p.Fix = said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", n.name), "`")
		}
		return p
	}
	if def.BadSetting != nil {
		return &problem.Problem{What: said.TextOf(def.BadSetting), Severity: problem.Error}
	}
	return nil
}

func (n *automation) checks(def *automationDefinition) []problem.Problem {
	out := n.fileProblems(def.Definition, def.Config)
	if kept := n.ping.Load(); kept != nil && kept.unkept != nil && onPings(def.On) {
		out = append(out, *kept.unkept)
	}
	return out
}

func (n *automation) Implies() []statustree.Node {
	return holdsItself(n, len(n.going()) > 0, n.needs())
}

func (n *automation) needs() Dependencies {
	def := n.shown()
	if def == nil {
		return nil
	}
	return dependenciesOf(n.g.app, def.Definition)
}

func (n *automation) edges() []edge { return n.g.lookup(n.needs()) }

func (n *automation) Below() []statustree.Node {
	out, def := append(below(n.edges()), known(n.g, &appStream{name: whatsAskedFor})), n.shown()
	if def == nil || def.On == nil || !n.g.app.hearsBuiltIn(def.On.Stream) {
		return out
	}
	if of, _ := n.g.streamCalled(def.On.Stream); of != nil {
		out = append(out, of)
	}
	return out
}

const rateWindow = time.Hour

var automationRuns = archive.Keep[history.Entry]{Newest: 3, Within: rateWindow, As: func(e history.Entry) history.Entry {
	kept := history.Entry{Run: e.Run, Unpriced: e.Unpriced, Counted: e.Counted}
	if r := e.Result; r != nil {
		kept.Result = &llm.Result{Backend: r.Backend, CostUSD: r.CostUSD}
	}
	return kept
}}

func (n *automation) keepsTime() bool {
	def := n.runnable()
	return def != nil && (def.Config.Schedule != "" || def.Config.Expect.Set())
}

type automation struct {
	installedWith[automationDefinition, *automationDefinition]
	inFlight   value[map[string]*automationDefinition]
	settings   value[map[string]string]
	memories   value[memory.List]
	paused     value[pause]
	automator  *Automator
	gaps       gaps.Log
	clockPlace ownValue[occurrence.Place]
	ping       value[pingKept]
	pinger     *Sensor
	folderIs   value[folderRead]
	heardPings value[bool]
	here       value[bool]
	waiting    waitingNotices
	unfiled    unsaved
}

func newAutomation(name string) *automation {
	n := &automation{}
	n.store, n.name = Hooks, name
	return n
}

func (n *automation) joined(g *graph) {
	n.FromFile.joined(g)
	runs, err := history.Runs(g.app.Layout.History(), n.name, automationRuns)
	if err != nil {
		logf("%s: its runs can't all be read: %v", n.name, err)
	}
	if n.gaps, err = gaps.Open(g.app.Layout.Gaps(n.name)); err != nil {
		logf("%s: its gaps can't all be read: %v", n.name, err)
	}
	g.tells(n, runs, theStatusOnly)
	g.tells(n, n.gaps, theStatusOnly)
	g.tellsWhatMoved(n, n.gaps, anyone, n.gaps.Taken)
	n.automator = &Automator{keptRuns: keptRuns{n.name, runs}}
}

func (a *App) runsOf(name string) (*archive.Archive[history.Entry], error) {
	if n := a.graph.automation(name); n != nil {
		return n.automator.runs, nil
	}
	return history.Runs(a.Layout.History(), name, archive.Keep[history.Entry]{})
}

func (a *App) gapsOf(name string) (gaps.Log, error) {
	if n := a.graph.automation(name); n != nil {
		return n.gaps, nil
	}
	return gaps.Open(a.Layout.Gaps(name))
}

func (a *App) runEntry(id string) (*history.Entry, error) {
	hook, _, err := history.Split(id)
	if err != nil {
		return nil, err
	}
	runs, err := a.runsOf(hook)
	if err != nil {
		return nil, err
	}
	return history.Read(runs, id)
}

func (n *automation) runnable() *automationDefinition {
	if def := n.definition.Load(); def != nil && def.BadSetting == nil {
		return def
	}
	return nil
}

func (n *automation) hears(stream, eventType string) bool {
	def := n.runnable()
	return def != nil && def.On != nil && def.On.Stream == stream && def.On.Matches(eventType)
}

const startGrace = 2 * time.Minute

func (n *automation) lateStart(now time.Time) (time.Time, bool) {
	def := n.runnable()
	if def == nil || busy(n.runs()) {
		return time.Time{}, false
	}
	return n.place().Overdue(n.name, def.Config.Schedule, now, startGrace)
}

func (n *automation) ownProblems() []problem.Problem {
	if n.gone() {
		return nil
	}
	def := n.shown()
	if p := n.wrongIn(def); p != nil {
		p.On = n
		return []problem.Problem{*p}
	}
	var out []problem.Problem
	if p := n.reviewOf(def).Problem; p != nil {
		p.On, p.What, p.Setup, p.Opens = n, said.T(n.name+" ", p.What), true, runstatus.Target{Hook: n.name, Section: def.Section()}.Aimed("")
		out = append(out, *p)
	}
	return append(out, n.checks(def)...)
}

func (n *automation) pausing() *value[pause] { return &n.paused }

func (n *automation) enabled() bool { return hasFile(n) && n.paused.Load() == nil }

func (n *automation) pastRate() *said.Text {
	if p := n.paused.Load(); p != nil {
		return p.PastRate
	}
	return nil
}

func (n *automation) entry() runstatus.Entry {
	return runstatus.Entry{Name: n.name, Enabled: n.enabled(), Ran: n.runs()}
}

func (n *automation) runs() runstatus.Ran {
	r := runstatus.Ran{LastRun: copied(n.automator.LastRun()), CatchingUp: n.gaps.CatchingUp()}
	if open := n.openGaps(time.Now()); len(open) > 0 {
		oldest := open[0]
		r.Gaps, r.OldestGap = len(open), &oldest
	}
	if last := r.LastRun; last != nil && last.Outcome == runstatus.OutcomeRunning && n.going()[last.ID] != nil {
		switch {
		case n.gone():
			last.Reason = "though its file is deleted"
		case !same(n.going()[last.ID], n.definition.Load()):
			last.Reason = "on the version before your edit"
		}
	}
	return r
}

type savedAutomation struct {
	savedInstallation
	Paused     *pause            `json:"paused,omitempty"`
	Settings   map[string]string `json:"settings,omitempty"`
	Memories   memory.List       `json:"memories,omitempty"`
	Clock      *occurrence.Place `json:"clock,omitempty"`
	Waiting    []string          `json:"waiting,omitempty"`
	HeardPings *bool             `json:"heardPings,omitempty"`
	Here       *bool             `json:"here,omitempty"`
}

func (n *automation) saved() any {
	v := savedAutomation{savedInstallation: n.kept(), Paused: n.paused.Load(), Settings: n.chosen(), Memories: n.remembered(), Clock: n.place().Kept(), Waiting: n.waiting.ids(), HeardPings: n.heardPings.Load(), Here: n.here.Load()}
	if v.empty() && v.Paused == nil && len(v.Settings) == 0 && len(v.Memories) == 0 && v.Clock == nil && len(v.Waiting) == 0 && v.HeardPings == nil && v.Here == nil {
		return nil
	}
	return v
}

func (n *automation) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedAutomation](states, key)
	n.keep(v.savedInstallation)
	n.paused.Store(v.Paused)
	n.settings.Store(&v.Settings)
	n.memories.Store(&v.Memories)
	n.clockPlace.Store(v.Clock)
	n.waiting.held.Store(&v.Waiting)
	n.heardPings.Store(v.HeardPings)
	n.here.Store(v.Here)
	return err
}

const automationKey = "automation:"

func (n *automation) Key() string { return automationKey + n.name }

func (n *automation) Target() runstatus.Target {
	t, e := runstatus.Target{Hook: n.name}, n.entry()
	t.Section = n.section()
	if _, run := runTrouble(n.name, e.LastRun, time.Now()); run != "" {
		t.Run = run
	} else if e.Gaps > 0 && e.OldestGap != nil {
		t.Run, t.Gaps = e.OldestGap.Run, true
	}
	return t.Aimed("")
}

func (n *automation) Verdict() statustree.Verdict {
	out := n.ownProblems()
	if e := n.entry(); e.Enabled {
		out = append(out, n.runProblems(e)...)
	}
	out = append(out, n.factProblems()...)
	off := !n.enabled()
	for i, p := range out {
		out[i].PassesPause = p.PassesPause || off && (n.pastRate() != nil || p.Setup && n.trusted.Load() == nil)
	}
	return statustree.Verdict{Problems: out}
}

func (n *automation) Activity() statustree.Activity {
	last := n.automator.LastRun()
	busy := last != nil && (last.Outcome == runstatus.OutcomeQueued || runningNow(last, time.Now()))
	return statustree.Activity{Off: !n.enabled() && !n.gone(), Idling: !busy}
}

func (n *automation) Combined(offered []any) []problem.Problem {
	def := n.runnable()
	if def == nil {
		return nil
	}
	_, out := n.allowlist(offeredIn(offered))
	return slices.Concat(cantRunOn(def.Definition, def.Config, offered), triggerProblems(def.Definition, offered), out)
}

func (n *automation) filed(err error) { n.unfiled.saved(n.name+"'s run history", err) }

func (n *automation) factProblems() []problem.Problem {
	out := n.unfiled.problems("the run history of " + n.name + " can't be saved")
	for i := range out {
		out[i].PassesPause = true
	}
	if why := n.pastRate(); why != nil {
		out = append(out, problem.Problem{What: said.T(n.name+" was paused: ", *why), Fix: said.T(said.Cmd(Hooks.Name(), "resume", n.name)), Severity: problem.Error})
	}
	waiting := len(n.waiting.ids())
	if err := notifications.Full(n.name, waiting); err != nil && n.enabled() {
		out = append(out, problem.Problem{What: said.TextOf(err), Fix: said.T(said.Cmd("notifications", "list", "--waiting")), Severity: problem.Error})
	}
	return append(out, waitingProblems(n.name, waiting)...)
}

func waitingProblems(name string, waiting int) []problem.Problem {
	if waiting == 0 {
		return nil
	}
	what := name + ": 1 notification waits for me to acknowledge it"
	if waiting > 1 {
		what = name + ": " + strconv.Itoa(waiting) + " notifications wait for me to acknowledge them"
	}
	return []problem.Problem{{What: said.T(what), Fix: said.T(said.Cmd("notifications", "list", "--waiting")),
		Severity: problem.Attention, PassesPause: true, Opens: runstatus.Target{Action: "show-notifications"}}}
}

func (n *automation) waitingNotices() *waitingNotices { return &n.waiting }

func (n *automation) runProblems(e runstatus.Entry) []problem.Problem {
	var out []problem.Problem
	if at, late := n.lateStart(time.Now()); late {
		out = append(out, problem.Problem{What: said.F("%s didn't start at %s: the daemon may be stuck", n.name, at.Local().Format("15:04")), Severity: problem.Error})
	}
	if what, run := runTrouble(e.Name, e.LastRun, time.Now()); !what.IsZero() {
		p := problem.Problem{What: what, Severity: problem.Error, StoppedBy: e.LastRun.StoppedBy}
		if run != "" {
			p.Fix = said.T(said.Cmd("runs", "show", run))
		}
		out = append(out, p)
	}
	if e.Gaps > 0 && e.OldestGap != nil {
		out = append(out, problem.Problem{What: said.T(e.Name + ": " + gapsText(e.Gaps, e.OldestGap.At)), Severity: problem.Attention,
			Fix: said.T(said.Cmd(Hooks.Name(), "catch-up", e.Name))})
	}
	if ran, ok := n.automator.runs.Newest(func(e history.Entry) bool { return e.Result != nil }); ok && ran.Unpriced != "" {
		out = append(out, problem.Problem{What: said.T(e.Name + "'s runs aren't counted toward the LLM budget: no price is known for " + ran.Unpriced), Severity: problem.Attention,
			Fix: said.T("run it on a model with a known price, or update "+product.Name+": `", said.Cmd("update"), "`")})
	}
	return out
}

func (rd *readiness) Check(ctx context.Context, a *App) {
	if rd.broken() || rd.def.Prompt == nil {
		return
	}
	from := len(rd.found)
	checkPrompt(ctx, a, *rd.def.Prompt, rd)
	for i := from; i < len(rd.found); i++ {
		rd.found[i].On, rd.found[i].Severity = rd.node, problem.Error
	}
}

func (rd readiness) entry(now time.Time) runstatus.Entry {
	n := rd.node
	e := runstatus.Entry{Name: n.name, Shown: runstatus.Shown{Section: n.section()}, Enabled: n.enabled(), Ran: n.runs()}
	facts := append(n.factProblems(), n.TendingProblems()...)
	for i := range facts {
		facts[i].On = n
	}
	e.Problems = reasonsWithUntrusted(append(slices.Clone(rd.found), facts...), rd.untrusted)
	if d := rd.def; d != nil && d.On != nil {
		e.Stream = d.On.Stream
	}
	if n.enabled() && !n.gone() && !rd.broken() && rd.standing() != occurrence.Held {
		e.NextRunAt = rd.Config.Next(n.name, now)
	}
	if e.LastRun != nil {
		e.LastRun.Health = e.LastRun.Outcome.Health()
	}
	if e.OldestGap != nil {
		e.GapsText = gapsText(e.Gaps, e.OldestGap.At)
	}
	e.Running, e.Target = runningNow(e.LastRun, now), runstatus.Target{Hook: e.Name, Section: e.Section}.Aimed("")
	e.Health = rd.tree.StatusOf(n).Health
	return e
}

func (n *automation) Shows(t *statustree.Tree) []runstatus.Entry {
	return []runstatus.Entry{n.assessIn(t).entry(t.Now())}
}

func (n *automation) Says(t *statustree.Tree) said.Text {
	if e := t.Shown(n)[0]; e.Enabled || n.gone() {
		return calm(e, t.Now())
	}
	return said.Text{}
}

func (g *graph) automation(name string) *automation {
	n, _ := g.keptIn(Hooks, name).(*automation)
	return n
}

func (g *graph) automationNamed(name string) (*automation, error) {
	o, err := g.owner(name)
	if err != nil {
		return nil, err
	}
	x, ok := o.(*automation)
	if !ok {
		return nil, fmt.Errorf("%s doesn't run", name)
	}
	return x, nil
}

func (n *automation) place() occurrence.Place {
	if p := n.clockPlace.Load(); p != nil {
		return *p
	}
	return occurrence.Place{}
}

func (n *automation) moveTo(p occurrence.Place) {
	if p != n.place() {
		n.clockPlace.Store(&p)
	}
}

func (n *automation) standsAlone() (RunConfig, bool) {
	def := n.runnable()
	if def == nil {
		return RunConfig{}, false
	}
	return def.Config, def.Config.StandsAlone
}

func (n *automation) gapRan(run runstatus.Run) error {
	if _, alone := n.standsAlone(); !alone {
		return nil
	}
	return n.gaps.Ended(run)
}

func (n *automation) openGaps(now time.Time) []runstatus.Gap {
	c, alone := n.standsAlone()
	if !alone {
		return []runstatus.Gap{}
	}
	return n.gaps.Shown(now.Add(-c.CatchUpWindow))
}

func (n *automation) staleGaps(now time.Time) ([]string, error) {
	def := n.runnable()
	if def == nil {
		return nil, nil
	}
	return n.gaps.Stale(now.Add(-def.Config.gapWindow()))
}

func (n *automation) dropLogs() error { return n.gaps.DropAll() }

func (n *automation) mayRun(def *automationDefinition, dryRun bool) error {
	if p := unusable(n.g.app, def.Definition); p != nil {
		return p.Err()
	}
	if def.BadSetting != nil || (dryRun && !def.Config.DryRunsNeedTrust) {
		return nil
	}
	why, err := n.reviewOf(def).untrusted()
	switch {
	case err != nil:
		return err
	case why.IsZero():
		return nil
	case dryRun:
		return said.Errorf("%s isn't trusted to run, even as a dry run: %s", n.name, why)
	}
	return said.Errorf("%s isn't trusted to run for real: %s (a dry run needs no trust)", n.name, why)
}

func (n *automation) streamPaused() bool {
	def := n.runnable()
	if def == nil || def.On == nil {
		return false
	}
	s, _ := n.g.keptIn(Streams, def.On.Stream).(*Stream)
	return s != nil && !s.enabled()
}
