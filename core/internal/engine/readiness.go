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
	return slices.DeleteFunc(slices.Clone(rd.node.state.Load().checks), func(p problem.Problem) bool { return !p.Setup })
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
	a := g.current()
	rd := Readiness{node: g.automation(x)}
	rd.all, rd.action = x.walk(a)
	var err error
	rd.Config, err = a.RunConfig(x)
	rd.node.define(x, rd.Config)
	if err != nil {
		rd.broken = true
		rd.Problems = []problem.Problem{{On: x, What: said.TextOf(err), Severity: problem.Error}}
		rd.node.state.Store(&automationState{checks: rd.Problems})
		return rd
	}
	checks := x.problems(a, rd.action)
	rd.node.state.Store(&automationState{checks: checks})
	rd.node.link(g.nodes(x.Dependencies(a)))
	all := problemsBelow(rd.node)
	for i := range all {
		if all[i].On == problem.Thing(rd.node) {
			all[i].On = x
		}
	}
	rd.Problems = problem.Errors(all)
	for _, p := range all {
		if p.Severity == problem.Attention {
			rd.Warnings = append(rd.Warnings, p.What.String())
		}
	}
	rd.distrusted = g.untrustedIn(a, rd.all)
	rd.stopping = append(problem.Errors(checks), rd.distrusted...)
	for _, p := range g.unmet(x.Dependencies(a)) {
		if p.On.(Dependency).outcome() == "" && !slices.ContainsFunc(rd.stopping, func(s problem.Problem) bool { return s.On == p.On }) {
			rd.stopping = append(rd.stopping, p)
		}
	}
	return rd
}

func (g *graph) automation(x *Automation) *automation {
	n, _, _ := g.keep(automationKey(x.Name()), func() Node { return newAutomationNode(x.Name()) })
	a := n.(*automation)
	a.x.Store(x)
	return a
}

func automationKey(name string) string { return "automation:" + name }

type automation struct {
	name  string
	x     atomic.Pointer[Automation]
	state atomic.Pointer[automationState]
	edges
	installationState
	hook   *Hook
	action atomic.Pointer[automationAction]
	limit  atomic.Pointer[dispatch.Limiter]
	ran    atomic.Pointer[runstatus.Ran]
}

func newAutomationNode(name string) *automation {
	return &automation{name: name, hook: &Hook{Name: name}}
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

type automationState struct {
	checks []problem.Problem
	ran    runstatus.Entry
	at     time.Time
}

func (n *automation) runs() runstatus.Ran {
	r := runstatus.Ran{}
	if own := n.ran.Load(); own != nil {
		r = cloned(*own)
	}
	if last := n.hook.LastRun(); last != nil {
		r.LastRun = new(cloned(*last))
	}
	return r
}

func (n *automation) changeRuns(change func(*runstatus.Ran)) {
	r := n.runs()
	change(&r)
	n.hook.last.Store(r.LastRun)
	r.LastRun = nil
	n.ran.Store(&r)
}

func (n *automation) saved() any {
	v := savedInstallation{Trust: n.trusted.Load()}
	if r := n.runs(); r != (runstatus.Ran{}) {
		v.Runs = &r
	}
	if v.Trust == nil && v.Runs == nil {
		return nil
	}
	return v
}

func (n *automation) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedInstallation](states, key)
	n.trusted.Store(v.Trust)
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
	t, st := runstatus.Target{Hook: n.name, Section: n.x.Load().Section()}, n.state.Load()
	if _, run := st.ran.RunTrouble(st.at); run != "" {
		t.Run = run
	} else if st.ran.Gaps > 0 && st.ran.OldestGap != nil {
		t.Run, t.Gaps = st.ran.OldestGap.Run, true
	}
	return t.Aimed("")
}

func (n *automation) held() bool {
	st := n.state.Load()
	last := st.ran.LastRun
	return !st.ran.Enabled || last != nil && (last.Outcome == runstatus.OutcomeRunning || last.Outcome == runstatus.OutcomeQueued)
}

func (n *automation) neverStarted() bool {
	return !n.state.Load().ran.Enabled && n.trusted.Load() == nil
}

func (n *automation) Problems() []problem.Problem {
	st := n.state.Load()
	out := slices.Clone(st.checks)
	if !st.ran.Enabled {
		return out
	}
	if what, run := st.ran.RunTrouble(st.at); !what.IsZero() {
		p := problem.Problem{What: what, Severity: problem.Error}
		if run != "" {
			p.Fix = said.T(said.Cmd("runs", "show", run))
		}
		out = append(out, p)
	}
	if e := st.ran; e.Gaps > 0 && e.OldestGap != nil {
		out = append(out, problem.Problem{What: said.T(e.Name+": ", runstatus.GapsSaid(e.Gaps, e.OldestGap.At)), Severity: problem.Attention,
			Fix: said.T(said.Cmd(Hooks.Name(), "catch-up", e.Name))})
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
	rd.node.state.Store(&automationState{checks: rd.node.state.Load().checks, ran: e, at: now})
	judge(&e, problemsBelow(rd.node), now)
	return e
}

func judge(e *runstatus.Entry, all []problem.Problem, now time.Time) {
	if !e.Enabled {
		e.Health, e.Summary = runstatus.HealthNone, "Paused"
		return
	}
	health, calm := e.Calm(now)
	if errs := problem.Errors(all); len(errs) > 0 {
		e.Health, e.Summary = runstatus.HealthError, errs[0].What.String()
		return
	}
	if busy := e.LastRun != nil && (e.LastRun.Outcome == runstatus.OutcomeRunning || e.LastRun.Outcome == runstatus.OutcomeQueued); len(all) > 0 && !busy {
		e.Health, e.Summary = runstatus.HealthAttention, all[0].What.String()
		return
	}
	e.Health, e.Summary = health, calm.String()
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
