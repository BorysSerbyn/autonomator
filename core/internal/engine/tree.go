package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Tree struct {
	App         *problem.Node
	Automations map[string]*problem.Node
	entries     []runstatus.Entry
}

type Facts struct {
	*runstatus.Facts
	Alive   bool
	Waiting []runstatus.Waiting
}

func (a *App) Tree(f Facts, now time.Time) (Tree, error) {
	all, broken, err := a.Runnables()
	if err != nil {
		return Tree{}, err
	}
	g := a.grower()
	t := Tree{App: &problem.Node{Problems: a.ownProblems(f, len(all)+len(broken))}, Automations: map[string]*problem.Node{}}
	for _, b := range broken {
		on := brokenHook{b.Name, b.stored.Section}
		n := &problem.Node{Thing: on, Problems: []problem.Problem{{On: on, What: said.TextOf(b.Err), Severity: problem.Error,
			Fix: said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", b.Name), "`")}}}
		t.Automations[b.Name], t.App.Below = n, append(t.App.Below, n)
		t.entries = append(t.entries, runstatus.Entry{Name: b.Name, Shown: runstatus.Shown{Section: b.stored.Section}, Enabled: true,
			Problems: []runstatus.Problem{{Text: said.TextOf(b.Err).String()}}})
	}
	for _, x := range all {
		rd := g.assess(x)
		e := a.entryOf(x, rd, f.Ran(x.Name()), now)
		if e.Enabled {
			t.App.Below = append(t.App.Below, rd.branch)
		}
		t.Automations[x.Name()], t.entries = rd.branch, append(t.entries, e)
	}
	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		if n := g.node(ExternalApp{name}, false); len(n.Problems) > 0 {
			t.App.Below = append(t.App.Below, n)
		}
	}
	for _, r := range f.Remotes {
		t.App.Below = append(t.App.Below, &problem.Node{Thing: remoteThing{r.Name, runstatus.Target{Action: "show-remotes", Remote: r.Name}}, Problems: remoteProblems(r, now)})
	}
	return t, nil
}

func (a *App) entryOf(x *Hook, rd Readiness, ran runstatus.Ran, now time.Time) runstatus.Entry {
	e := x.trigger.standing(a, x, rd, now).entry
	e.Ran = ran
	if c := ran.CatchingUp; c != nil && !a.CatchingUp(x.Name()) && !c.StartedAt.After(now) {
		e.CatchingUp = nil
	}
	e.Settle(now)
	if e.Enabled {
		rd.branch.Problems = append(rd.branch.Problems, ranProblems(x, e, now)...)
	}
	judge(&e, rd.branch, now)
	return e
}

func judge(e *runstatus.Entry, n *problem.Node, now time.Time) {
	if !e.Enabled {
		e.Health, e.Summary = runstatus.HealthNone, "Paused"
		return
	}
	health, calm := e.Calm(now)
	all := n.All()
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

type brokenHook struct{ name, section string }

func (b brokenHook) Name() string { return b.name }
func (b brokenHook) Target() runstatus.Target {
	return runstatus.Target{Hook: b.name, Section: b.section}.Aimed("")
}

type remoteThing struct {
	name   string
	target runstatus.Target
}

func (r remoteThing) Name() string             { return r.name }
func (r remoteThing) Target() runstatus.Target { return r.target }

type ranOf struct {
	x      *Hook
	target runstatus.Target
}

func (r ranOf) Name() string             { return r.x.Name() }
func (r ranOf) Target() runstatus.Target { return r.target }

type waitingOn struct{ id string }

func (w waitingOn) Name() string           { return w.id }
func (waitingOn) Target() runstatus.Target { return runstatus.Target{Action: "show-notifications"} }

func ranProblems(x *Hook, e runstatus.Entry, now time.Time) []problem.Problem {
	var out []problem.Problem
	if what, run := e.RunTrouble(now); !what.IsZero() {
		p := problem.Problem{On: ranOf{x, runstatus.Target{Hook: x.Name(), Section: x.Section(), Run: run}.Aimed("")}, What: what, Severity: problem.Error}
		if run != "" {
			p.Fix = said.T(said.Cmd("runs", "show", run))
		}
		out = append(out, p)
	}
	if e.Gaps > 0 && e.OldestGap != nil {
		t := runstatus.Target{Hook: x.Name(), Section: x.Section(), Run: e.OldestGap.Run, Gaps: true}.Aimed("")
		out = append(out, problem.Problem{On: ranOf{x, t}, What: said.T(x.Name()+": ", runstatus.GapsSaid(e.Gaps, e.OldestGap.At)), Severity: problem.Attention,
			Fix: said.T(said.Cmd(Hooks.Name(), "catch-up", x.Name()))})
	}
	return out
}

func remoteProblems(r runstatus.Remote, now time.Time) []problem.Problem {
	on := remoteThing{r.Name, runstatus.Target{Action: "show-remotes", Remote: r.Name}}
	if r.Down() {
		return []problem.Problem{{On: on, What: runstatus.RemoteDown(r, now), Fix: runstatus.RemoteFix(r), Severity: problem.Error}}
	}
	var out []problem.Problem
	for _, why := range r.Reasons {
		why = runstatus.OnRemote(r.Name, why)
		p := problem.Problem{On: remoteThing{r.Name, why.Target}, What: said.T(why.Text), Fix: said.T(why.Detail), Severity: problem.Attention, Setup: why.Setup}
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

func (a *App) ownProblems(f Facts, automations int) []problem.Problem {
	var out []problem.Problem
	add := func(what, fix said.Text, severity problem.Severity, setup bool) {
		out = append(out, problem.Problem{What: what, Fix: fix, Severity: severity, Setup: setup})
	}
	if !f.Alive {
		add(said.T("the scheduler isn't running, or stopped responding"), said.T(said.Cmd("login-items", "start")), problem.Error, false)
	}
	if !f.Problem.IsZero() {
		add(said.T("the scheduler can't work: ", f.Problem), said.Text{}, problem.Error, false)
	}
	for _, w := range f.Waiting {
		out = append(out, problem.Problem{On: waitingOn{w.ID}, What: said.T(w.Title + " waits for me to acknowledge it"),
			Fix: said.T(said.Cmd("notifications", "ack", w.ID)), Severity: problem.Attention})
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
	if automations == 0 {
		add(said.T("no "+Hooks.Name()+" are installed yet"), said.T(said.Cmd("templates", "list")), problem.Attention, true)
	}
	return out
}

func appTarget(p problem.Problem) runstatus.Target {
	switch {
	case p.On != nil:
		return p.On.Target()
	case p.Setup:
		return runstatus.Target{Action: "show-setup"}
	}
	return runstatus.Target{Action: "show-app"}
}
