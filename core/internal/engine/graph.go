package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type appNode struct {
	alive            bool
	schedulerProblem said.Text
	backend          llm.State
	backendErr       error
	migration        error
	leftAsIs         []string
	secrets          []problem.Problem
	usageWhy         string
	usageUnread      bool
	automations      int
	below, paused    []Node
}

func (*appNode) Name() string             { return "" }
func (*appNode) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (n *appNode) Below() []Node          { return n.below }

func (n *appNode) Problems() []problem.Problem {
	var out []problem.Problem
	add := func(what, fix said.Text, severity problem.Severity, setup bool) {
		out = append(out, problem.Problem{What: what, Fix: fix, Severity: severity, Setup: setup})
	}
	if !n.alive {
		add(said.T("the scheduler isn't running, or stopped responding"), said.T(said.Cmd("login-items", "start")), problem.Error, false)
	}
	if !n.schedulerProblem.IsZero() {
		add(said.T("the scheduler can't work: ", n.schedulerProblem), said.Text{}, problem.Error, false)
	}
	if n.backendErr != nil {
		add(said.TextOf(n.backendErr), said.Text{}, problem.Error, true)
	} else if b := n.backend; !b.Problem.IsZero() {
		fix := said.Text{}
		if b.SignIn != "" {
			fix = said.T(said.Cmd("sign-in", b.SignIn))
		}
		add(b.Status(), fix, problem.Error, true)
	}
	if n.migration != nil {
		add(said.T("the data folder can't be converted: "+n.migration.Error()), said.T("fix what it says: the next command tries again"), problem.Error, true)
	}
	for _, left := range n.leftAsIs {
		add(said.T("left as it was when converting what an earlier version left: "+left), said.T("fix what it says: the next command tries again"), problem.Error, true)
	}
	for _, p := range n.secrets {
		add(p.What, p.Fix, problem.Error, false)
	}
	if n.usageUnread {
		add(said.T("the plan's usage can't be read: "+n.usageWhy), said.T(said.Cmd("usage", "install")), problem.Error, true)
	}
	if n.automations == 0 {
		add(said.T("no "+Hooks.Name()+" are installed yet"), said.T(said.Cmd("templates", "list")), problem.Attention, true)
	}
	return out
}

func (a *App) appNode(alive bool, problem said.Text, automations int) *appNode {
	n := &appNode{alive: alive, schedulerProblem: problem, migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(),
		secrets: a.SecretsProblems(), automations: automations}
	n.backend, n.backendErr = a.BackendReady()
	if why, installed, ok, _ := a.planUsageUnread(); ok && !installed {
		n.usageWhy, n.usageUnread = why, true
	}
	return n
}

type leaf struct{}

func (leaf) Below() []Node { return nil }

type brokenHook struct {
	leaf
	b Broken
}

func (b brokenHook) Name() string { return b.b.Name }
func (b brokenHook) Target() runstatus.Target {
	return runstatus.Target{Hook: b.b.Name, Section: b.b.stored.Section}.Aimed("")
}
func (b brokenHook) Problems() []problem.Problem {
	return []problem.Problem{{What: said.TextOf(b.b.Err), Severity: problem.Error, Fix: said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", b.b.Name), "`")}}
}

type waitingNote struct {
	leaf
	w runstatus.Waiting
}

func (n waitingNote) Name() string           { return n.w.ID }
func (waitingNote) Target() runstatus.Target { return runstatus.Target{Action: "show-notifications"} }
func (n waitingNote) Problems() []problem.Problem {
	return []problem.Problem{{What: said.T(n.w.Title + " waits for me to acknowledge it"), Fix: said.T(said.Cmd("notifications", "ack", n.w.ID)), Severity: problem.Attention}}
}

type remoteNode struct {
	r  runstatus.Remote
	at time.Time
}

func (n *remoteNode) Name() string { return n.r.Name }
func (n *remoteNode) Target() runstatus.Target {
	return runstatus.Target{Action: "show-remotes", Remote: n.r.Name}
}

func (n *remoteNode) Problems() []problem.Problem {
	if n.r.Down() {
		return []problem.Problem{{What: runstatus.RemoteDown(n.r, n.at), Fix: runstatus.RemoteFix(n.r), Severity: problem.Error}}
	}
	for _, why := range n.r.Reasons {
		if why.Health == runstatus.HealthError {
			return nil
		}
	}
	if n.r.Health == runstatus.HealthError {
		return []problem.Problem{{What: said.T(n.r.Name + " has a problem"), Severity: problem.Error}}
	}
	return nil
}

func (n *remoteNode) Below() []Node {
	var out []Node
	for _, why := range n.r.Reasons {
		if !n.r.Down() {
			out = append(out, remoteReason{why: runstatus.OnRemote(n.r.Name, why)})
		}
	}
	return out
}

type remoteReason struct {
	leaf
	why runstatus.Reason
}

func (r remoteReason) Name() string             { return r.why.Remote }
func (r remoteReason) Target() runstatus.Target { return r.why.Target }
func (r remoteReason) Problems() []problem.Problem {
	p := problem.Problem{What: said.T(r.why.Text), Fix: said.T(r.why.Detail), Severity: problem.Attention, Setup: r.why.Setup}
	if r.why.Health == runstatus.HealthError {
		p.Severity = problem.Error
	}
	return []problem.Problem{p}
}

func (a *App) graph(f *runstatus.Facts, alive bool, waiting []runstatus.Waiting, now time.Time) (*appNode, []runstatus.Entry, error) {
	all, broken, err := a.Runnables()
	if err != nil {
		return nil, nil, err
	}
	g := a.grower()
	top := a.appNode(alive, f.Problem, len(all)+len(broken))
	var entries []runstatus.Entry
	for _, b := range broken {
		top.below = append(top.below, brokenHook{b: b})
		entries = append(entries, runstatus.Entry{Name: b.Name, Shown: runstatus.Shown{Section: b.stored.Section}, Enabled: true,
			Problems: []runstatus.Problem{{Text: said.TextOf(b.Err).String()}}})
	}
	for _, x := range all {
		rd := g.assess(x)
		e := a.entryOf(x, rd, f.Ran(x.Name()), now)
		if e.Enabled {
			top.below = append(top.below, rd.node)
		} else {
			top.paused = append(top.paused, rd.node)
		}
		entries = append(entries, e)
	}
	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		top.below = append(top.below, g.node(row{ExternalApp{name}, false}))
	}
	for _, w := range waiting {
		top.below = append(top.below, waitingNote{w: w})
	}
	for _, r := range f.Remotes {
		top.below = append(top.below, &remoteNode{r: r, at: now})
	}
	return top, entries, nil
}
