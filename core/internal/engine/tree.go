package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Tree struct {
	App         *problem.Node
	Automations map[string]*problem.Node
}

func (a *App) Tree(ctx context.Context, status *runstatus.Status, now time.Time) (Tree, error) {
	all, broken, err := a.Runnables()
	if err != nil {
		return Tree{}, err
	}
	if status == nil {
		status = &runstatus.Status{}
	}
	g := a.grower()
	t := Tree{App: &problem.Node{Problems: a.ownProblems(ctx, status, now, len(all)+len(broken))}, Automations: map[string]*problem.Node{}}
	for _, b := range broken {
		n := &problem.Node{Thing: brokenHook(b.Name), Problems: []problem.Problem{{On: brokenHook(b.Name), What: said.TextOf(b.Err), Severity: problem.Error,
			Fix: said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", b.Name), "`")}}}
		t.Automations[b.Name], t.App.Below = n, append(t.App.Below, n)
	}
	for _, x := range all {
		rd := g.assess(x)
		n := rd.branch
		if rd.broken || rd.Config.Enabled {
			n.Problems = append(n.Problems, ranProblems(x, status.Entry(x.Name()), now)...)
			t.App.Below = append(t.App.Below, n)
		}
		t.Automations[x.Name()] = n
	}
	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		if n := g.node(ExternalApp{name}, false); len(n.Problems) > 0 {
			t.App.Below = append(t.App.Below, n)
		}
	}
	for _, r := range status.Remotes {
		t.App.Below = append(t.App.Below, &problem.Node{Thing: remoteCore(r.Name), Problems: remoteProblems(r, now)})
	}
	return t, nil
}

type brokenHook string

func (b brokenHook) Name() string { return string(b) }

type remoteCore string

func (r remoteCore) Name() string { return string(r) }

func ranProblems(x *Hook, e runstatus.Entry, now time.Time) []problem.Problem {
	var out []problem.Problem
	if why := e.RunTrouble(now); !why.Says.IsZero() {
		p := problem.Problem{On: x, What: why.Says, Severity: problem.Error}
		if !why.DetailSays.IsZero() {
			p.What = said.T(why.Says, ": ", why.DetailSays)
		}
		if why.Run != "" {
			p.Fix = said.T(said.Cmd("runs", "show", why.Run))
		}
		out = append(out, p)
	}
	if e.Gaps > 0 && e.OldestGap != nil {
		out = append(out, problem.Problem{On: x, What: runstatus.GapsSaid(e.Gaps, e.OldestGap.At), Severity: problem.Attention,
			Fix: said.T(said.Cmd(Hooks.Name(), "catch-up", x.Name()))})
	}
	return out
}

func remoteProblems(r runstatus.Remote, now time.Time) []problem.Problem {
	on := remoteCore(r.Name)
	if r.Down() {
		return []problem.Problem{{On: on, What: runstatus.RemoteDown(r, now), Fix: runstatus.RemoteFix(r), Severity: problem.Error}}
	}
	var out []problem.Problem
	for _, why := range r.Reasons {
		p := problem.Problem{On: on, What: said.T(r.Name+": ", why.Says), Severity: problem.Attention}
		if why.Says.IsZero() {
			p.What = said.T(r.Name + ": " + why.Text)
		}
		if why.Health == runstatus.HealthError {
			p.Severity = problem.Error
		}
		out = append(out, p)
	}
	if r.Health == runstatus.HealthError && len(problem.Errors(out)) == 0 {
		out = append(out, problem.Problem{On: on, What: said.T(r.Name + " has a problem"), Severity: problem.Error})
	}
	return out
}

func (a *App) ownProblems(ctx context.Context, status *runstatus.Status, now time.Time, automations int) []problem.Problem {
	var out []problem.Problem
	add := func(what, fix said.Text, severity problem.Severity, setup bool) {
		out = append(out, problem.Problem{What: what, Fix: fix, Severity: severity, Setup: setup})
	}
	if !status.SchedulerAlive(now) {
		add(said.T("the scheduler isn't running, or stopped responding"), said.T(said.Cmd("login-items", "start")), problem.Error, false)
	}
	if !status.ProblemSays.IsZero() || status.Problem != "" {
		add(said.T("the scheduler can't work: ", status.ProblemSays, status.Problem), said.Text{}, problem.Error, false)
	}
	for _, w := range status.Waiting {
		add(said.T(w.Title+" waits for me to acknowledge it"), said.T(said.Cmd("notifications", "ack", w.ID)), problem.Attention, false)
	}
	if b, err := a.BackendReady(); err != nil {
		add(said.TextOf(err), said.Text{}, problem.Error, true)
	} else if !b.Problem.IsZero() {
		fix := said.Text{}
		if b.SignIn != "" {
			fix = said.T(said.Cmd("sign-in", b.SignIn))
		}
		add(b.Status(), fix, problem.Error, true)
	}
	if err := a.MigrationProblem(); err != nil {
		add(said.T("the data folder can't be converted: "+err.Error()), said.T("fix what it says: the next command tries again"), problem.Error, true)
	}
	for _, left := range a.Layout.LeftAsIs() {
		add(said.T("left as it was when converting what an earlier version left: "+left), said.T("fix what it says: the next command tries again"), problem.Error, true)
	}
	for _, p := range a.SecretsProblems() {
		add(p.What, p.Fix, problem.Error, false)
	}
	if why, installed, ok, _ := a.planUsageUnread(); ok && !installed {
		add(said.T("the plan's usage can't be read: "+why), said.T(said.Cmd("usage", "install")), problem.Error, true)
	}
	if r, err := a.Usage(ctx, now); err != nil {
		add(said.T("the usage limit can't be checked: "+err.Error()), said.Text{}, problem.Error, false)
	} else if r.Over {
		add(said.T("scheduled runs don't start: "+r.Reason), said.T(r.Fix), problem.Error, false)
	}
	if automations == 0 {
		add(said.T("no "+Hooks.Name()+" are installed yet"), said.T(said.Cmd("templates", "list")), problem.Attention, true)
	}
	return out
}
