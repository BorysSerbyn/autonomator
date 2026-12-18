package engine

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Readiness struct {
	Config   RunConfig
	Problems []problem.Problem
	Tools    []mcp.Tool
	Warnings []string

	broken      bool
	stopping    []problem.Problem
	distrusted  []problem.Problem
	node        *automation
	all, action []node
}

func (rd Readiness) runs() bool { return !rd.broken && len(rd.stopping) == 0 }

func (rd Readiness) self() []problem.Problem {
	if rd.broken {
		return nil
	}
	return slices.DeleteFunc(rd.node.ownProblems(), func(p problem.Problem) bool { return !p.Setup })
}

func (rd Readiness) untrusted() []problem.Problem {
	return append(rd.self(), rd.distrusted...)
}

func (rd Readiness) onlyTrust() bool {
	untrusted := rd.untrusted()
	if rd.broken || len(untrusted) == 0 {
		return false
	}
	return !slices.ContainsFunc(rd.stopping, func(p problem.Problem) bool {
		return !slices.ContainsFunc(untrusted, func(u problem.Problem) bool { return u.On == p.On })
	})
}

func (rd Readiness) Err() error {
	if len(rd.Problems) == 0 {
		return nil
	}
	return rd.Problems[0].Err()
}

func (g *graph) assess(x *Automation) Readiness {
	n := g.automation(x)
	def := n.def.Load()
	if def == nil || def.x != x {
		def = g.define(n, x)
	}
	rd := Readiness{node: n, Config: def.config, all: def.all, action: def.action}
	if def.broken != nil {
		rd.broken = true
		rd.Problems = []problem.Problem{{On: x, What: said.TextOf(def.broken), Severity: problem.Error}}
		return rd
	}
	all := append(n.ownProblems(), problemsBelow(n.Below()...)...)
	for i := range all {
		if all[i].On == nil || all[i].On == problem.Thing(n) {
			all[i].On = x
		}
	}
	rd.Problems = problem.Errors(all)
	for _, p := range all {
		if p.Severity == problem.Attention {
			rd.Warnings = append(rd.Warnings, p.What.String())
		}
	}
	a := g.current()
	rd.distrusted = g.untrustedIn(a, rd.all)
	rd.stopping = append(problem.Errors(n.ownProblems()), rd.distrusted...)
	for _, p := range unmetIn(n.Below()) {
		if p.On.(Dependency).outcome() == "" && !slices.ContainsFunc(rd.stopping, func(s problem.Problem) bool { return s.On == p.On }) {
			rd.stopping = append(rd.stopping, p)
		}
	}
	return rd
}

func (g *graph) defineAll() {
	all, _, _ := g.current().Runnables()
	for _, x := range all {
		g.define(g.automation(x), x)
	}
}

func (g *graph) define(n *automation, x *Automation) *automationDef {
	a := g.current()
	def := &automationDef{x: x}
	def.all, def.action = x.walk(a)
	def.config, def.broken = a.RunConfig(x)
	n.approve(a, x)
	if def.broken == nil {
		def.checks = x.problems(a, def.action)
		n.define(x, def.config)
		n.link(g.nodes(x.Dependencies(a)))
	}
	n.def.Store(def)
	return def
}

func (g *graph) automation(x *Automation) *automation {
	n, _ := g.keep(automationKey(x.Name()), func() Node { return newAutomationNode(x.Name(), &g.ticked) })
	return n.(*automation)
}

func automationKey(name string) string { return "automation:" + name }

type automation struct {
	name string
	def  atomic.Pointer[automationDef]
	edges
	installationState
	hook    *Hook
	action  atomic.Pointer[automationAction]
	limit   atomic.Pointer[dispatch.Limiter]
	ran     atomic.Pointer[runstatus.Ran]
	gaps    atomic.Pointer[gapsKept]
	waiting atomic.Int32
	ticked  *atomic.Pointer[time.Time]
}

type automationDef struct {
	x           *Automation
	config      RunConfig
	broken      error
	checks      []problem.Problem
	all, action []node
}

func newAutomationNode(name string, ticked *atomic.Pointer[time.Time]) *automation {
	return &automation{name: name, hook: &Hook{Name: name}, ticked: ticked}
}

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
		return []problem.Problem{{What: said.TextOf(def.broken), Severity: problem.Error}}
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
	return def != nil && (def.broken != nil || def.config.Enabled)
}

func (n *automation) entry() runstatus.Entry {
	return runstatus.Entry{Name: n.name, Enabled: n.enabled(), Ran: n.runs()}
}

func (n *automation) runs() runstatus.Ran {
	r := n.kept()
	gaps, _ := n.openGaps(time.Now())
	r.Gaps, r.OldestGap = runstatus.GapsOf(gaps)
	return r
}

func (n *automation) kept() runstatus.Ran {
	r := runstatus.Ran{}
	if own := n.ran.Load(); own != nil {
		r = *own
	}
	r.LastRun, r.CatchingUp = copied(n.hook.LastRun()), copied(r.CatchingUp)
	return r
}

func (n *automation) changeRuns(change func(*runstatus.Ran)) {
	r := n.kept()
	change(&r)
	n.hook.last.Store(r.LastRun)
	n.ran.Store(&runstatus.Ran{CatchingUp: r.CatchingUp})
}

func (n *automation) recorded(occurrence string) bool {
	if last := n.hook.LastRun(); last != nil && last.Occurrence == occurrence && last.Outcome != runstatus.OutcomeRunning && last.Outcome != runstatus.OutcomeQueued {
		return true
	}
	kept := n.gaps.Load()
	return kept != nil && slices.ContainsFunc(kept.gaps, func(g runstatus.Gap) bool { return g.Occurrence == occurrence && g.Run != "" })
}

func (n *automation) saved() any {
	v := savedInstallation{Trust: n.trusted.Load(), PausedPastRate: n.pausedPastRate.Load()}
	if r := n.kept(); r != (runstatus.Ran{}) {
		v.Runs = &r
	}
	if v.Trust == nil && v.Runs == nil && v.PausedPastRate == nil {
		return nil
	}
	return v
}

func (n *automation) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedInstallation](states, key)
	n.trusted.Store(v.Trust)
	n.pausedPastRate.Store(v.PausedPastRate)
	n.changeRuns(func(r *runstatus.Ran) {
		*r = runstatus.Ran{}
		if v.Runs != nil {
			*r = *v.Runs
		}
	})
	return err
}

func (n *automation) Name() string { return n.name }

func (n *automation) Target() runstatus.Target {
	t, e := runstatus.Target{Hook: n.name}, n.entry()
	if def := n.def.Load(); def != nil {
		t.Section = def.x.Section()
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

func (n *automation) pausedByMe() bool {
	return !n.enabled() && n.pausedPastRate.Load() == nil
}

func (n *automation) pausedProblems() []problem.Problem {
	if n.pausedByMe() {
		return nil
	}
	return n.Problems()
}

func (n *automation) neverStarted() bool {
	return !n.enabled() && n.trusted.Load() == nil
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
	if n.waiting.Load() >= notifications.MaxWaiting {
		out = append(out, problem.Problem{What: said.F("%d notifications of %s are waiting to be acknowledged: it can't ask for more until some are", notifications.MaxWaiting, n.name),
			Fix: said.T(said.Cmd("notifications", "list", "--waiting")), Severity: problem.Error})
	}
	return out
}

func (rd *Readiness) Check(ctx context.Context, a *App, x *Automation) {
	if rd.broken {
		return
	}
	from := len(rd.Problems)
	x.action.check(ctx, a, rd)
	for i := from; i < len(rd.Problems); i++ {
		rd.Problems[i].On, rd.Problems[i].Severity = x, problem.Error
	}
}

func (a *App) entryOf(x *Automation, rd Readiness, ran runstatus.Ran, now time.Time) runstatus.Entry {
	e := x.entry(rd, now)
	e.Ran = ran
	e.Settle(now)
	all := problemsBelow(rd.node)
	if !e.Enabled {
		all = rd.node.pausedProblems()
	}
	judge(&e, all, now)
	return e
}

func judge(e *runstatus.Entry, all []problem.Problem, now time.Time) {
	if !e.Enabled && len(all) == 0 {
		e.Health, e.Summary = runstatus.HealthNone, "Paused"
		return
	}
	if e.Busy() {
		all = problem.Errors(all)
	}
	e.Health, e.Summary = problem.Health(all), e.Calm(now).String()
	if p := problem.Worst(all); p != nil {
		e.Summary = p.What.String()
	}
}

type runsAsked struct{}

func (*runsAsked) answer(_ context.Context, g *graph) (any, error) { return g.runs(), nil }

func (g *graph) runs() *runstatus.Facts {
	f := &runstatus.Facts{Hooks: map[string]runstatus.Ran{}}
	for _, o := range g.owners() {
		if x, ok := o.(*automation); ok {
			f.Hooks[x.name] = x.runs()
		}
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

func (g *graph) countWaiting() {
	f := g.notes().own()
	for _, o := range g.owners() {
		if x, ok := o.(*automation); ok {
			x.waiting.Store(int32(f.WaitingFor(x.name)))
		}
	}
}
