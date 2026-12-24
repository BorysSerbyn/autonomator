package engine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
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
	unready   error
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
	return len(rd.untrusted) == 0 && len(rd.blocked) == 0 && rd.unready == nil
}

func (rd readiness) listens() bool {
	on, ok := rd.given()
	return on && ok
}

func (rd readiness) given() (on, ok bool) {
	if rd.node.gone() {
		return false, false
	}
	return rd.node.enabled() && rd.runs(), !rd.broken() && !rd.stalled()
}

func (rd readiness) stalled() bool {
	return rd.Config.Schedule != "" && rd.node.enabled() && (len(rd.blocked) > 0 || rd.unready != nil)
}

func (g *graph) assess(name string) (readiness, error) {
	n, err := g.automationNamed(name)
	if err != nil {
		return readiness{}, err
	}
	return n.assess(), nil
}

func (g *graph) assessed() []readiness {
	var out []readiness
	t := statustree.NewTree(time.Now())
	for _, n := range installed[*automation](g) {
		out = append(out, n.assessIn(t))
	}
	return out
}

func (n *automation) assess() readiness { return n.assessIn(statustree.NewTree(time.Now())) }

func (n *automation) assessIn(t *statustree.Tree) readiness {
	def := n.shown()
	rd := readiness{node: n, def: def, wrong: n.wrongIn(def), tree: t, unready: n.g.unready(n)}
	if def != nil {
		rd.Config = def.Config
	}
	own := append(n.problemsOf(def), t.Combined(n)...)
	below := n.belowOf(def)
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

func (n *automation) defined() Installation {
	if def := n.definition.Load(); def != nil {
		return def
	}
	return nil
}

func (n *automation) take(x Installation, why *unloaded) bool {
	def, _ := x.(*automationDefinition)
	if x != nil || why != nil {
		n.startsPaused()
	}
	if def != nil {
		def = n.settled(def)
		if onPings(def.On) {
			n.heardPings.Store(true)
		}
	}
	return takeInto(&n.Installed, &n.definition, def, why)
}

func (n *automation) written() bool {
	n.Installed.written()
	if hasFile(n) {
		return false
	}
	n.paused.Store(&pause{})
	return true
}

func (n *automation) startsPaused() {
	if n.saved() == nil {
		n.paused.Store(&pause{})
	}
	n.here.Store(true)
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
	out := fileProblems(n.g.app, def.Definition, def.Config)
	if kept := n.ping.Load(); kept != nil && kept.unkept != nil && onPings(def.On) {
		out = append(out, *kept.unkept)
	}
	return out
}

func (n *automation) Implies() []statustree.Node {
	return holdsItself(n, len(n.going()) > 0, n.needs())
}

func (n *automation) needs() Dependencies { return n.needsOf(n.shown()) }

func (n *automation) needsOf(def *automationDefinition) Dependencies {
	if def == nil {
		return nil
	}
	return dependenciesOf(n.g.app, def.Definition)
}

func (n *automation) edges() []edge { return n.edgesOf(n.shown()) }

func (n *automation) edgesOf(def *automationDefinition) []edge { return n.g.lookup(n.needsOf(def)) }

func (n *automation) Below() []statustree.Node { return n.belowOf(n.shown()) }

func (n *automation) belowOf(def *automationDefinition) []statustree.Node {
	out := below(n.edgesOf(def))
	if def == nil || def.On == nil || !n.g.app.hearsBuiltIn(def.On.Stream) {
		return out
	}
	if of, _ := n.g.streamCalled(def.On.Stream); of != nil {
		out = append(out, of)
	}
	return out
}

type automation struct {
	Installed
	definition atomic.Pointer[automationDefinition]
	inFlight   atomic.Pointer[map[string]*automationDefinition]
	settings   atomic.Pointer[map[string]string]
	memories   atomic.Pointer[memory.List]
	paused     atomic.Pointer[pause]
	hook       *Hook
	gaps       gaps.Log
	marks      atomic.Pointer[clock.Marks]
	ping       atomic.Pointer[pingKept]
	heardPings atomic.Bool
	here       atomic.Bool
	waiting    waitingNotices
	unfiled    unsaved
}

func newAutomation(name string) *automation {
	return &automation{Installed: Installed{store: Hooks, name: name}}
}

func (n *automation) joined(g *graph) {
	n.Installed.joined(g)
	runs, err := history.Runs(g.app.Layout.History(), n.name, automationRuns)
	if err != nil {
		logf("%s: its runs can't all be read: %v", n.name, err)
	}
	if n.gaps, err = gaps.Open(g.app.Layout.Gaps(n.name)); err != nil {
		logf("%s: its gaps can't all be read: %v", n.name, err)
	}
	n.hook = &Hook{Name: n.name, trigger: n.trigger, runs: runs, act: func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
		return carryOut(ctx, g.app, d, submit)
	}}
}

func (a *App) runsOf(name string) (*archive.Archive[history.Entry], error) {
	if a.graph != nil {
		if n := a.graph.automation(name); n != nil {
			return n.hook.runs, nil
		}
	}
	return history.Runs(a.Layout.History(), name, archive.Keep[history.Entry]{})
}

func (a *App) gapsOf(name string) (gaps.Log, error) {
	if a.graph != nil {
		if n := a.graph.automation(name); n != nil {
			return n.gaps, nil
		}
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

func (n *automation) trigger() Trigger {
	def := n.runnable()
	switch {
	case def == nil:
	case def.On != nil:
		return Trigger{Stream: def.On.Stream, Event: def.On.Type}
	case def.Config.Schedule != "":
		return Trigger{Stream: theClock, Event: string(def.Config.Schedule)}
	}
	return Trigger{}
}

func (n *automation) hears(stream, eventType string) bool { return n.hook.hears(stream, eventType) }

func (n *automation) lateStart(now time.Time) (time.Time, bool) {
	def := n.runnable()
	if def == nil || busy(n.runs()) {
		return time.Time{}, false
	}
	return n.g.clock().overdue(n.name, def.Config.Schedule, now)
}

func (n *automation) ownProblems() []problem.Problem { return n.problemsOf(n.shown()) }

func (n *automation) problemsOf(def *automationDefinition) []problem.Problem {
	if n.gone() {
		return nil
	}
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

func (n *automation) pausing() *atomic.Pointer[pause] { return &n.paused }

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
	r := runstatus.Ran{LastRun: copied(n.hook.LastRun()), CatchingUp: n.gaps.CatchingUp()}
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
	Clock      *clock.Marks      `json:"clock,omitempty"`
	Waiting    []string          `json:"waiting,omitempty"`
	HeardPings bool              `json:"heardPings,omitempty"`
	Here       bool              `json:"here,omitempty"`
}

func (n *automation) saved() any {
	v := savedAutomation{savedInstallation: n.kept(), Paused: n.paused.Load(), Settings: n.chosen(), Memories: n.remembered(), Waiting: n.waiting.ids(), HeardPings: n.heardPings.Load(), Here: n.here.Load()}
	if m := n.marked(); m != (clock.Marks{}) {
		v.Clock = &m
	}
	if v.empty() && v.Paused == nil && len(v.Settings) == 0 && len(v.Memories) == 0 && v.Clock == nil && len(v.Waiting) == 0 && !v.HeardPings && !v.Here {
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
	n.marks.Store(v.Clock)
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
	last := n.hook.LastRun()
	busy := last != nil && (last.Outcome == runstatus.OutcomeQueued || runningNow(last, time.Now()))
	return statustree.Activity{Off: !n.enabled() && !n.gone(), Idling: !busy}
}

func (n *automation) Combined(offered []any) []problem.Problem {
	def := n.runnable()
	if def == nil {
		return nil
	}
	_, out := n.allowlist(offeredIn(offered))
	return append(n.triggerProblems(def.Definition, offered), out...)
}

func (n *automation) filed(err error) effect {
	if n.unfiled.saved(n.name+"'s run history", err) {
		return changed(n)
	}
	return changed()
}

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
		p := problem.Problem{What: what, Severity: problem.Error}
		if run != "" {
			p.Fix = said.T(said.Cmd("runs", "show", run))
		}
		out = append(out, p)
	}
	if e.Gaps > 0 && e.OldestGap != nil {
		out = append(out, problem.Problem{What: said.T(e.Name + ": " + gapsText(e.Gaps, e.OldestGap.At)), Severity: problem.Attention,
			Fix: said.T(said.Cmd(Hooks.Name(), "catch-up", e.Name))})
	}
	if ran, ok := n.hook.runs.Newest(func(e history.Entry) bool { return e.Result != nil }); ok && ran.Unpriced != "" {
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
	if _, given := rd.given(); given && n.enabled() {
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

type runsAsked struct{}

func (*runsAsked) answer(_ context.Context, g *graph) (any, error) { return g.runs(), nil }

type RunFacts struct {
	Hooks map[string]runstatus.Ran
}

func (f *RunFacts) Ran(name string) runstatus.Ran {
	if f == nil {
		return runstatus.Ran{}
	}
	return f.Hooks[name]
}

func (g *graph) runs() *RunFacts {
	f := &RunFacts{Hooks: map[string]runstatus.Ran{}}
	for _, x := range installed[*automation](g) {
		f.Hooks[x.name] = x.runs()
	}
	return f
}

func (a *App) RunFacts() (*RunFacts, error) {
	return answered[*RunFacts](a, &runsAsked{})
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

func (g *graph) marks(h *Hook) clock.Marks {
	if x := g.automation(h.Name); x != nil && x.hook == h {
		return x.marked()
	}
	return clock.Marks{}
}

func (n *automation) marked() clock.Marks {
	if m := n.marks.Load(); m != nil {
		return *m
	}
	return clock.Marks{}
}

func (n *automation) listenedUpTo(at time.Time) bool {
	m := n.marked()
	if m.Listening == nil {
		return false
	}
	m.Listening = &occurrence.Listening{Schedule: m.Listening.Schedule, Since: at}
	return n.mark(m)
}

func (n *automation) mark(m clock.Marks) (moved bool) {
	moved = m != n.marked()
	n.marks.Store(&m)
	return moved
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
