package engine

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Readiness struct {
	Config RunConfig
	Tools  []mcp.Tool

	node      *automation
	found     []problem.Problem
	untrusted []problem.Problem
	blocked   []problem.Problem
}

func (rd Readiness) Problems() []problem.Problem { return problem.Errors(rd.found) }

func (rd Readiness) warnings() []string {
	var out []string
	for _, p := range rd.found {
		if p.Severity == problem.Attention {
			out = append(out, p.What.String())
		}
	}
	return out
}

func (rd Readiness) Err() error {
	if ps := rd.Problems(); len(ps) > 0 {
		return ps[0].Err()
	}
	return nil
}

func (rd Readiness) broken() bool { return rd.node.def.Load().broken != nil }

func (rd Readiness) runs() bool { return len(rd.untrusted) == 0 && len(rd.blocked) == 0 }

func (rd Readiness) given() (on, ok bool) {
	c := rd.Config
	stalled := c.Schedule != "" && c.Enabled && len(rd.blocked) > 0
	return c.Enabled && rd.runs(), !rd.broken() && !stalled
}

func (g *graph) assess(x *Automation) Readiness {
	n := g.automation(x.Name())
	if n.def.Load() == nil {
		g.define(n, x)
	}
	return n.assess()
}

func (g *graph) assessed() []Readiness {
	var out []Readiness
	for _, n := range installed[*automation](g) {
		if n.def.Load() != nil {
			out = append(out, n.assess())
		} else if x, err := g.current().Runnable(n.name); err == nil {
			out = append(out, g.assess(x))
		}
	}
	return out
}

func (n *automation) assess() Readiness {
	def := n.def.Load()
	rd := Readiness{node: n, Config: def.config}
	rd.Config.Enabled = n.enabled()
	own := n.ownProblems()
	rd.found = append(slices.Clone(own), problemsBelow(n.Below()...)...)
	for i := range rd.found {
		if rd.found[i].On == nil && def.x != nil {
			rd.found[i].On = def.x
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
	for _, p := range unmetIn(n.Below()) {
		named := func(s problem.Problem) bool { return s.On == p.On }
		if p.On.(Dependency).outcome() == "" && !slices.ContainsFunc(rd.untrusted, named) && !slices.ContainsFunc(rd.blocked, named) {
			rd.blocked = append(rd.blocked, p)
		}
	}
	return rd
}

func (g *graph) defineAll() {
	all, broken, _ := g.current().Runnables()
	for _, x := range all {
		g.define(g.automation(x.Name()), x)
	}
	for _, b := range broken {
		g.automation(b.Name).def.Store(&automationDef{section: b.Section(), broken: &problem.Problem{
			What: said.T(b.Name+" doesn't load: ", said.TextOf(b.Err)), Severity: problem.Error,
			Fix: said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", b.Name), "`")}})
	}
}

func (g *graph) define(n *automation, x *Automation) {
	a := g.current()
	def := &automationDef{x: x, section: x.Section()}
	var err error
	def.config, err = a.RunConfig(x)
	n.approve(a, x)
	if err != nil {
		def.broken = &problem.Problem{On: x, What: said.TextOf(err), Severity: problem.Error}
	} else {
		def.action = g.nodes(x.action.dependencies(a))
		n.link(g.nodes(x.Dependencies(a)))
		def.checks = x.problems(a, needsOf(def.action), def.config)
		n.define(x, def.config)
	}
	n.def.Store(def)
}

func (g *graph) automation(name string) *automation {
	n, _ := g.keep(automationKey(name), g.newAutomation(name))
	return n.(*automation)
}

func automationKey(name string) string { return "automation:" + name }

type automation struct {
	name string
	def  atomic.Pointer[automationDef]
	links
	installationState
	hook       *Hook
	action     atomic.Pointer[automationAction]
	limit      atomic.Pointer[dispatch.Limiter]
	catchingUp atomic.Pointer[runstatus.CatchingUp]
	gaps       atomic.Pointer[openGaps]
	marks      atomic.Pointer[gapMarks]
	ticked     *atomic.Pointer[time.Time]
	notes      *coreNotes
}

type automationDef struct {
	x       *Automation
	section string
	config  RunConfig
	broken  *problem.Problem
	checks  []problem.Problem
	action  []edge
}

func (g *graph) newAutomation(name string) func() Node {
	notes := &g.top().coreNotes
	return func() Node { return &automation{name: name, hook: &Hook{Name: name}, ticked: &g.ticked, notes: notes} }
}

func (n *automation) ownHook() *Hook { return n.hook }

func (n *automation) lateStart(now time.Time) (time.Time, bool) {
	def, ticked := n.def.Load(), n.ticked.Load()
	if def == nil || ticked == nil || def.broken != nil || def.config.Schedule == "" || n.held() {
		return time.Time{}, false
	}
	next, err := def.config.Schedule.Next(n.name, *ticked)
	return next.At(), err == nil && now.Sub(next.At()) > runstatus.SchedulerGrace
}

type automationAction struct {
	n *automation
	x *Automation
	c RunConfig
}

func (n *automation) define(x *Automation, c RunConfig) {
	act := &automationAction{n: n, x: x, c: c}
	n.action.Store(act)
	n.hook.swap(Trigger{On: x.On(), Trigger: c.Trigger}, act, c.Queued)
}

func (n *automation) ownProblems() []problem.Problem {
	def := n.def.Load()
	if def == nil {
		return nil
	}
	if def.broken != nil {
		return []problem.Problem{*def.broken}
	}
	x := def.x
	var out []problem.Problem
	switch why, p := n.trustState(); {
	case !why.IsZero():
		out = append(out, problem.Problem{On: x, What: said.T(x.Name()+" isn't trusted (", why, ")"), Fix: TrustCommand(x), Severity: problem.Error, Setup: true})
	case p != nil:
		out = append(out, problem.Problem{On: x, What: said.T(x.Name()+" ", p.What), Severity: problem.Error, Setup: true})
	}
	return append(out, def.checks...)
}

func (n *automation) enabled() bool {
	def := n.def.Load()
	return def != nil && (def.broken != nil || def.config.Enabled) && n.pausedPastRate.Load() == nil
}

func (n *automation) pausedByMe() bool { return !n.enabled() && n.pausedPastRate.Load() == nil }

func (n *automation) entry() runstatus.Entry {
	return runstatus.Entry{Name: n.name, Enabled: n.enabled(), Ran: n.runs()}
}

func (n *automation) runs() runstatus.Ran {
	r := runstatus.Ran{LastRun: copied(n.hook.LastRun()), CatchingUp: copied(n.catchingUp.Load())}
	r.Gaps, r.OldestGap = runstatus.GapsOf(n.openGaps(time.Now()))
	return r
}

type savedAutomation struct {
	savedInstallation
	Runs *runstatus.Ran `json:"runs,omitempty"`
	gapMarks
}

func (n *automation) saved() any {
	v := savedAutomation{savedInstallation{Trust: n.trusted.Load(), PausedPastRate: n.pausedPastRate.Load()}, nil, n.marked()}
	if last := n.hook.LastRun(); last != nil {
		v.Runs = &runstatus.Ran{LastRun: last}
	}
	if v.Trust == nil && v.Runs == nil && v.PausedPastRate == nil && len(v.Dismissed) == 0 && len(v.Backfilled) == 0 {
		return nil
	}
	return v
}

func (n *automation) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedAutomation](states, key)
	n.trusted.Store(v.Trust)
	n.pausedPastRate.Store(v.PausedPastRate)
	n.marks.Store(&v.gapMarks)
	var last *runstatus.Run
	if v.Runs != nil {
		last = v.Runs.LastRun
	}
	n.hook.last.Store(last)
	return err
}

func (n *automation) Name() string { return n.name }
func (n *automation) Key() string  { return automationKey(n.name) }

func (n *automation) Target() runstatus.Target {
	t, e := runstatus.Target{Hook: n.name}, n.entry()
	if def := n.def.Load(); def != nil {
		t.Section = def.section
	}
	if _, run := e.RunTrouble(time.Now()); run != "" {
		t.Run = run
	} else if e.Gaps > 0 && e.OldestGap != nil {
		t.Run, t.Gaps = e.OldestGap.Run, true
	}
	return t.Aimed("")
}

func (n *automation) held() bool {
	return n.pausedByMe() || n.runs().Busy()
}

func (n *automation) passing(own []problem.Problem) ([]problem.Problem, bool) {
	switch {
	case n.enabled():
		return own, true
	case !n.pausedByMe():
		return own, false
	case n.trusted.Load() == nil:
		return slices.DeleteFunc(own, func(p problem.Problem) bool { return !p.Setup }), false
	}
	return nil, false
}

func (n *automation) Problems() []problem.Problem {
	out := n.ownProblems()
	e := n.entry()
	if !e.Enabled {
		if why := n.pausedPastRate.Load(); why != nil {
			out = append(out, problem.Problem{What: said.T(n.name+" was paused: ", *why), Fix: said.T(said.Cmd(Hooks.Name(), "resume", n.name)), Severity: problem.Error})
		}
		return out
	}
	if at, late := n.lateStart(time.Now()); late {
		out = append(out, problem.Problem{What: said.F("%s didn't start at %s: the daemon may be stuck", n.name, at.Local().Format("15:04")), Severity: problem.Error})
	}
	if what, run := e.RunTrouble(time.Now()); !what.IsZero() {
		p := problem.Problem{What: what, Severity: problem.Error}
		if run != "" {
			p.Fix = said.T(said.Cmd("runs", "show", run))
		}
		out = append(out, p)
	}
	if e.Gaps > 0 && e.OldestGap != nil {
		out = append(out, problem.Problem{What: said.T(e.Name+": ", runstatus.GapsSaid(e.Gaps, e.OldestGap.At)), Severity: problem.Attention,
			Fix: said.T(said.Cmd(Hooks.Name(), "catch-up", e.Name))})
	}
	if err := n.notes.read().Full(n.name); err != nil {
		out = append(out, problem.Problem{What: said.TextOf(err), Fix: said.T(said.Cmd("notifications", "list", "--waiting")), Severity: problem.Error})
	}
	return out
}

func (rd *Readiness) Check(ctx context.Context, a *App, x *Automation) {
	if rd.broken() {
		return
	}
	from := len(rd.found)
	x.action.check(ctx, a, rd)
	for i := from; i < len(rd.found); i++ {
		rd.found[i].On, rd.found[i].Severity = x, problem.Error
	}
}

func (rd Readiness) entry(now time.Time) runstatus.Entry {
	n, def := rd.node, rd.node.def.Load()
	e := runstatus.Entry{Name: n.name, Shown: runstatus.Shown{Section: def.section}, Enabled: n.enabled(), Ran: n.runs()}
	for _, p := range rd.Problems() {
		e.Problems = append(e.Problems, runstatus.Problem{Text: p.What.String(), Fix: p.Fix.String(), Setup: p.Setup})
	}
	if def.x != nil && def.x.On() != nil {
		e.Stream = def.x.On().Stream
	}
	if _, given := rd.given(); given {
		e.NextRunAt = rd.Config.Next(n.name, now)
	}
	e.Settle(now)
	var reasons []runstatus.Reason
	if !n.pausedByMe() {
		for _, p := range passedUp(n) {
			if !e.Busy() || p.Severity == problem.Error {
				reasons = append(reasons, reasonOf(p))
			}
		}
	}
	e.Health, e.Summary = runstatus.HealthOf(reasons, e.Enabled), "Paused"
	if why := runstatus.Worst(reasons); why != nil {
		e.Summary = why.Text
	} else if e.Enabled {
		e.Summary = e.Calm(now).String()
	}
	return e
}

type runsAsked struct{}

func (*runsAsked) answer(_ context.Context, g *graph) (any, error) { return g.runs(), nil }

func (g *graph) runs() *runstatus.Facts {
	f := &runstatus.Facts{Hooks: map[string]runstatus.Ran{}}
	for _, x := range installed[*automation](g) {
		f.Hooks[x.name] = x.runs()
	}
	return f
}

func (a *App) RunFacts() (*runstatus.Facts, error) {
	return answered[*runstatus.Facts](a, &runsAsked{})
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
