package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/files"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type readiness struct {
	Config RunConfig
	Tools  []mcp.Tool

	node      *automation
	def       *automationDef
	tree      *statustree.Tree
	found     []problem.Problem
	untrusted []problem.Problem
	blocked   []problem.Problem
}

func (rd readiness) Problems() []problem.Problem { return problem.Errors(rd.found) }

func (rd readiness) Err() error {
	if ps := rd.Problems(); len(ps) > 0 {
		return ps[0].Err()
	}
	return nil
}

func (rd readiness) broken() bool { return rd.def.broken != nil }

func (rd readiness) runs() bool { return len(rd.untrusted) == 0 && len(rd.blocked) == 0 }

func (rd readiness) listens() bool {
	on, ok := rd.given()
	return on && ok
}

func (rd readiness) given() (on, ok bool) {
	c := rd.Config
	stalled := c.Schedule != "" && c.Enabled && len(rd.blocked) > 0
	return c.Enabled && rd.runs(), !rd.broken() && !stalled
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
		if def := n.def(); def != nil {
			out = append(out, n.assessOf(def, t))
		}
	}
	return out
}

func (n *automation) assess() readiness { return n.assessIn(statustree.NewTree(time.Now())) }

func (n *automation) assessIn(t *statustree.Tree) readiness {
	def := n.def()
	if def == nil {
		def = &automationDef{}
	}
	return n.assessOf(def, t)
}

func (n *automation) assessOf(def *automationDef, t *statustree.Tree) readiness {
	rd := readiness{node: n, def: def, tree: t, Config: def.config}
	rd.Config.Enabled = n.enabledBy(def)
	own := append(n.problemsOf(def), t.Combined(n)...)
	below := below(n.edgesOf(def))
	rd.found = append(slices.Clone(own), t.ProblemsBelow(below...)...)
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

func (n *automation) def() *automationDef {
	if n.g == nil {
		return nil
	}
	a := n.g.app
	def, _ := files.Parsed(a.files, a.Layout.Data(), "automation "+n.name, func() (*automationDef, error) { return n.read(), nil })
	return def
}

func (n *automation) read() *automationDef {
	a := n.g.app
	found, p := n.loaded()
	switch {
	case p != nil && !Hooks.Exists(a, n.name):
		return nil
	case p != nil:
		return &automationDef{section: automations.Scheduled.Section, broken: &problem.Problem{
			What: said.T(n.name+" ", p.What), Severity: problem.Error,
			Fix: said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", n.name), "`")}}
	}
	d := found.(*automationInstallation).Definition
	def := &automationDef{parsed: &d, section: d.Stored.Section}
	var err error
	if def.config, err = a.runConfig(d); err != nil {
		def.broken = &problem.Problem{What: said.TextOf(err), Severity: problem.Error}
	}
	return def
}

func (n *automation) checks(def *automationDef) []problem.Problem {
	d := *def.parsed
	out := fileProblems(n.g.app, d, def.config)
	if kept := n.ping.Load(); kept != nil && kept.unkept != nil && onPings(d.On) {
		out = append(out, *kept.unkept)
	}
	return out
}

func (n *automation) edges() []edge { return n.edgesOf(n.def()) }

func (n *automation) edgesOf(def *automationDef) []edge {
	if def == nil || def.parsed == nil {
		return nil
	}
	return n.g.lookup(dependenciesOf(n.g.app, *def.parsed))
}

func (n *automation) Below() []statustree.Node { return below(n.edges()) }

type automation struct {
	Installed
	pausedPastRate atomic.Pointer[said.Text]
	hook           *Hook
	gaps           gaps.Log
	caughtUp       atomic.Pointer[runstatus.CaughtUp]
	heard          atomic.Pointer[clock.Marks]
	ping           atomic.Pointer[pingKept]
	clock          *atomic.Pointer[clock.State]
	waiting        waitingNotices
}

type automationDef struct {
	parsed  *automations.Definition
	section string
	config  RunConfig
	broken  *problem.Problem
}

func (g *graph) newAutomation(name string) *automation {
	runs, err := history.Runs(g.app.Layout.History(), name, automationRuns)
	if err != nil {
		logf("%s: its runs can't all be read: %v", name, err)
	}
	open, err := gaps.Open(g.app.Layout.Gaps(name))
	if err != nil {
		logf("%s: its gaps can't all be read: %v", name, err)
	}
	n := &automation{Installed: Installed{store: Hooks, name: name}, gaps: open, clock: &g.clock().state}
	n.hook = &Hook{Name: name, trigger: n.trigger, runs: runs, act: func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
		return carryOut(ctx, g.app, d, submit)
	}}
	return n
}

func (a *App) runsOf(name string) (*archive.Archive[history.Entry], error) {
	if a.graph != nil {
		if n, err := a.graph.automationNamed(name); err == nil {
			return n.hook.runs, nil
		}
	}
	return history.Runs(a.Layout.History(), name, archive.Keep[history.Entry]{})
}

func (a *App) gapsOf(name string) (gaps.Log, error) {
	if a.graph != nil {
		if n, err := a.graph.automationNamed(name); err == nil {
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

func (n *automation) trigger() Trigger {
	if act := n.act(); act != nil {
		return triggerOf(act.d, act.c)
	}
	return Trigger{}
}

func (n *automation) act() *automationAction {
	def := n.def()
	if def == nil || def.broken != nil {
		return nil
	}
	return &automationAction{n: n, d: *def.parsed, c: def.config}
}

func (n *automation) hears(stream, eventType string) bool { return n.hook.hears(stream, eventType) }

func (n *automation) lateStart(now time.Time) (time.Time, bool) {
	def, st := n.def(), n.clock.Load()
	var ticked *time.Time
	if st != nil {
		ticked = st.Ticked
	}
	if def == nil || ticked == nil || def.broken != nil || def.config.Schedule == "" || busy(n.runs()) {
		return time.Time{}, false
	}
	next, err := def.config.Schedule.Next(n.name, *ticked)
	return next.At(), err == nil && now.Sub(next.At()) > schedulerGrace
}

type automationAction struct {
	n *automation
	d automations.Definition
	c RunConfig
}

func triggerOf(d automations.Definition, c RunConfig) Trigger {
	switch {
	case d.On != nil:
		return Trigger{Stream: d.On.Stream, Event: d.On.Type}
	case c.Schedule != "":
		return Trigger{Stream: theClock, Event: string(c.Schedule)}
	}
	return Trigger{}
}

func (n *automation) ownProblems() []problem.Problem { return n.problemsOf(n.def()) }

func (n *automation) problemsOf(def *automationDef) []problem.Problem {
	if def == nil {
		return nil
	}
	if def.broken != nil {
		p := *def.broken
		p.On = n
		return []problem.Problem{p}
	}
	var out []problem.Problem
	if p := n.review().Problem; p != nil {
		p.On, p.What, p.Setup, p.Opens = n, said.T(n.name+" ", p.What), true, runstatus.Target{Hook: n.name, Section: def.section}.Aimed("")
		out = append(out, *p)
	}
	return append(out, n.checks(def)...)
}

func (n *automation) enabled() bool { return n.enabledBy(n.def()) }

func (n *automation) enabledBy(def *automationDef) bool {
	return def != nil && (def.broken != nil || def.config.Enabled) && n.pausedPastRate.Load() == nil
}

func (n *automation) pausedByMe() bool { return !n.enabled() && n.pausedPastRate.Load() == nil }

func (n *automation) entry() runstatus.Entry {
	return runstatus.Entry{Name: n.name, Enabled: n.enabled(), Ran: n.runs()}
}

func (n *automation) runs() runstatus.Ran {
	r := runstatus.Ran{LastRun: copied(n.hook.LastRun()), CatchingUp: n.gaps.CatchingUp(), CaughtUp: n.caughtUp.Load()}
	if open := n.openGaps(time.Now()); len(open) > 0 {
		oldest := open[0]
		r.Gaps, r.OldestGap = len(open), &oldest
	}
	return r
}

type savedAutomation struct {
	savedInstallation
	PausedPastRate *said.Text   `json:"pausedPastRate,omitempty"`
	Clock          *clock.Marks `json:"clock,omitempty"`
	Waiting        []string     `json:"waiting,omitempty"`
}

func (n *automation) saved() any {
	v := savedAutomation{savedInstallation: savedInstallation{Trust: n.trusted.Load()}, PausedPastRate: n.pausedPastRate.Load(), Waiting: n.waiting.ids()}
	if m := n.heard.Load(); m != nil && *m != (clock.Marks{}) {
		v.Clock = m
	}
	if v.Trust == nil && v.PausedPastRate == nil && v.Clock == nil && len(v.Waiting) == 0 {
		return nil
	}
	return v
}

func (n *automation) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedAutomation](states, key)
	n.trusted.Store(v.Trust)
	n.pausedPastRate.Store(v.PausedPastRate)
	n.heard.Store(v.Clock)
	n.waiting.held.Store(&v.Waiting)
	return err
}

const automationKey = "automation:"

func (n *automation) Key() string { return automationKey + n.name }

func (n *automation) Target() runstatus.Target {
	t, e := runstatus.Target{Hook: n.name}, n.entry()
	if def := n.def(); def != nil {
		t.Section = def.section
	}
	if _, run := runTrouble(n.name, e.LastRun, time.Now()); run != "" {
		t.Run = run
	} else if e.Gaps > 0 && e.OldestGap != nil {
		t.Run, t.Gaps = e.OldestGap.Run, true
	}
	return t.Aimed("")
}

func (n *automation) Verdict() statustree.RunVerdict {
	out := n.ownProblems()
	if e := n.entry(); e.Enabled {
		out = append(out, n.runProblems(e)...)
	}
	out = append(out, n.factProblems()...)
	off := !n.enabled()
	for i, p := range out {
		out[i].PassesPause = p.PassesPause || off && (!n.pausedByMe() || p.Setup && n.trusted.Load() == nil)
	}
	last := n.runs().LastRun
	busy := last != nil && (last.Outcome == runstatus.OutcomeQueued || runningNow(last, time.Now()))
	return statustree.RunVerdict{Verdict: statustree.Verdict{Problems: out}, Off: off, Idling: !busy}
}

func (n *automation) Combined(offered []any) []problem.Problem {
	def := n.def()
	if def == nil || def.parsed == nil || def.broken != nil {
		return nil
	}
	_, out := n.allowlist(offeredIn(offered))
	return append(n.triggerProblems(*def.parsed, offered), out...)
}

func (n *automation) factProblems() []problem.Problem {
	var out []problem.Problem
	if why := n.pausedPastRate.Load(); why != nil {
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

func (rd *readiness) Check(ctx context.Context, a *App, d automations.Definition) {
	if rd.broken() || d.Prompt == nil {
		return
	}
	from := len(rd.found)
	checkPrompt(ctx, a, d, rd)
	for i := from; i < len(rd.found); i++ {
		rd.found[i].On, rd.found[i].Severity = rd.node, problem.Error
	}
}

func (rd readiness) entry(now time.Time) runstatus.Entry {
	n, def := rd.node, rd.def
	e := runstatus.Entry{Name: n.name, Shown: runstatus.Shown{Section: def.section}, Enabled: n.enabled(), Ran: n.runs()}
	facts := n.factProblems()
	for i := range facts {
		facts[i].On = n
	}
	e.Problems = reasonsWithUntrusted(append(slices.Clone(rd.found), facts...), rd.untrusted)
	if d := def.parsed; d != nil && d.On != nil {
		e.Stream = d.On.Stream
	}
	if _, given := rd.given(); given {
		e.NextRunAt = rd.Config.Next(n.name, now)
	}
	if e.LastRun != nil {
		e.LastRun.Health = e.LastRun.Outcome.Health()
	}
	if e.OldestGap != nil {
		e.GapsText = gapsText(e.Gaps, e.OldestGap.At)
	}
	e.Running, e.Target = runningNow(e.LastRun, now), runstatus.Target{Hook: e.Name, Section: e.Section}.Aimed("")
	reasons := problem.Reasons(slices.DeleteFunc(rd.tree.PassedUp(n), func(p problem.Problem) bool { return busy(e.Ran) && p.Severity != problem.Error }))
	e.Health, e.Summary = statustree.Health(reasons, e.Enabled), "Paused"
	if why := statustree.Worst(reasons); why != nil {
		e.Summary = why.Text
	} else if e.Enabled {
		e.Summary = calm(e, now).String()
	}
	return e
}

func (n *automation) Shows(t *statustree.Tree) []runstatus.Entry {
	return []runstatus.Entry{n.assessIn(t).entry(t.Now())}
}

func (n *automation) Says(t *statustree.Tree) said.Text {
	if e := t.Shown(n)[0]; e.Enabled {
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
	if x, ok := known(g, &automation{Installed: Installed{store: Hooks, name: h.Name}}); ok && x.hook == h {
		if m := x.heard.Load(); m != nil {
			return *m
		}
	}
	return clock.Marks{}
}

func (g *graph) mark(name string, m clock.Marks) error {
	if x, ok := known(g, &automation{Installed: Installed{store: Hooks, name: name}}); ok {
		x.heard.Store(&m)
		return nil
	}
	return g.edit((&automation{Installed: Installed{store: Hooks, name: name}}).Key(), func(raw json.RawMessage) (json.RawMessage, error) {
		entry := map[string]json.RawMessage{}
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &entry); err != nil {
				return nil, err
			}
		}
		marks, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		entry["clock"] = marks
		return json.Marshal(entry)
	})
}

func (n *automation) standsAlone() (RunConfig, bool) {
	def := n.def()
	if def == nil || def.broken != nil {
		return RunConfig{}, false
	}
	return def.config, def.config.StandsAlone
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
	def := n.def()
	if def == nil || def.broken != nil {
		return nil, nil
	}
	return n.gaps.Stale(now.Add(-def.config.gapWindow()))
}

func (n *automation) forgotten(g *graph) error {
	return errors.Join(n.gaps.DropAll(), g.notifyTool().notices().Drop(n.waiting.ids()...))
}
