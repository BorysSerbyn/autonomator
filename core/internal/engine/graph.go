package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type appNode struct {
	state   atomic.Pointer[coreState]
	backend atomic.Pointer[backendReading]
	usage   atomic.Pointer[usage.Report]
	coreNotes
	below               []Node
	paused              []*automation
	gatherers           []*Hook
	checkingPermissions *Hook
	streams             []streams.Run
}

func (g *graph) top() *appNode { return g.hold(appKey, func() Node { return &appNode{} }).(*appNode) }

type coreState struct {
	schedulerProblem said.Text
	migration        error
	leftAsIs         []string
	secrets          []problem.Problem
	waiting          []runstatus.Waiting
	streamsFailing   []said.Text
}

type backendReading struct {
	state       llm.State
	settings    []string
	chosen      bool
	err         error
	usageWhy    string
	usageUnread bool
}

func (g *graph) app() *appNode {
	n, kept, _ := g.keep(appKey, func() Node { return &appNode{} })
	top := n.(*appNode)
	top.below, top.paused = nil, nil
	if !kept {
		g.grew.Store(true)
	}
	return top
}

func readBackend(_ context.Context, a *App, n Node) error {
	r := backendReading{}
	b, err := a.Backend()
	if err == nil {
		r.state, r.settings = llm.StateOf(b), b.Info().Settings
		r.chosen, err = a.BackendChosen()
	}
	r.err = err
	why, installed, ok, err := a.planUsageUnread()
	if ok && !installed {
		r.usageWhy, r.usageUnread = why, true
	}
	n.(*appNode).backend.Store(&r)
	return err
}

func (b *backendReading) choose() said.Text {
	t := said.T("choose the backend: `", said.Cmd("settings", "set", "llm.backend", "<backend>"), "`")
	for _, key := range b.settings {
		t = said.T(t, ", `", said.Cmd("settings", "set", key, "<value>"), "`")
	}
	return t
}

var measureUsage = func(ctx context.Context, a *App) (usage.Report, error) { return a.Usage(ctx, time.Now()) }

func readUsage(ctx context.Context, a *App, n Node) error {
	r, err := measureUsage(ctx, a)
	if err != nil {
		return err
	}
	n.(*appNode).usage.Store(&r)
	return nil
}

func (*appNode) Name() string             { return "" }
func (*appNode) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (n *appNode) Below() []Node          { return n.below }

func (n *appNode) Problems() []problem.Problem {
	var out []problem.Problem
	st := n.state.Load()
	add := func(what, fix said.Text, severity problem.Severity, setup bool) {
		p := problem.Problem{What: what, Fix: fix, Severity: severity, Setup: setup}
		if setup {
			p.Opens = runstatus.Target{Action: "show-setup"}
		}
		out = append(out, p)
	}
	if !st.schedulerProblem.IsZero() {
		add(said.T("the scheduler can't work: ", st.schedulerProblem), said.Text{}, problem.Error, false)
	}
	b := n.backend.Load()
	switch {
	case b == nil:
	case b.err != nil:
		add(said.TextOf(b.err), said.Text{}, problem.Error, true)
	case !b.state.Problem.IsZero():
		fix := b.choose()
		if b.state.SignIn != "" {
			fix = said.T("sign in: `", said.Cmd("auth", "login", b.state.SignIn), "`; or ", fix)
		}
		add(b.state.Status(), fix, problem.Error, true)
	case !b.chosen:
		add(said.T("no model backend is chosen yet: prompts run with the default, "+b.state.Name), b.choose(), problem.Attention, true)
	}
	if st.migration != nil {
		add(said.T("the data folder can't be converted: "+st.migration.Error()), said.T("fix what it says: the next command tries again"), problem.Error, true)
	}
	for _, left := range st.leftAsIs {
		add(said.T("left as it was when converting what an earlier version left: "+left), said.T("fix what it says: the next command tries again"), problem.Error, true)
	}
	for _, p := range st.secrets {
		add(p.What, p.Fix, problem.Error, false)
	}
	if b != nil && b.usageUnread {
		add(said.T("the plan's usage can't be read: "+b.usageWhy), said.T("read it from the Claude Code status line instead: `", said.Cmd("usage", "statusline", "install"), "`"), problem.Error, true)
	}
	if u := n.usage.Load(); u != nil && u.Over {
		add(said.T("scheduled runs don't start: "+u.Reason), said.T(u.Fix), problem.Attention, false)
	}
	for _, failing := range st.streamsFailing {
		add(failing, said.Text{}, problem.Error, false)
	}
	for _, h := range n.gatherers {
		if run := h.LastRun(); run != nil && run.Outcome == runstatus.OutcomeFailed {
			add(said.T("can't "+h.Name+": "+run.Reason), said.Text{}, problem.Attention, false)
		}
	}
	for _, w := range st.waiting {
		out = append(out, problem.Problem{What: said.T(w.Title + " waits for me to acknowledge it"), Fix: said.T(said.Cmd("notifications", "ack", w.ID)),
			Severity: problem.Attention, Opens: runstatus.Target{Action: "show-notifications"}})
	}
	return out
}

func (a *App) coreState(problem said.Text, waiting []runstatus.Waiting, own []streams.Run) *coreState {
	st := &coreState{schedulerProblem: problem, migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(),
		secrets: a.SecretsProblems(), waiting: waiting}
	states := a.StreamStates()
	for _, r := range own {
		if s := states[r.Stream.Name]; s != nil && !s.Failing().IsZero() {
			st.streamsFailing = append(st.streamsFailing, said.T("can't "+r.Stream.Name+": ", s.Failing()))
		}
	}
	return st
}

type brokenHook struct{ b Broken }

func (brokenHook) Below() []Node { return nil }

func (b brokenHook) Name() string { return b.b.Name }
func (b brokenHook) Target() runstatus.Target {
	return runstatus.Target{Hook: b.b.Name, Section: b.b.stored.Section}.Aimed("")
}
func (b brokenHook) Problems() []problem.Problem {
	return []problem.Problem{{What: said.TextOf(b.b.Err), Severity: problem.Error, Fix: said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", b.b.Name), "`")}}
}

type remoteNode struct {
	name  string
	state atomic.Pointer[remoteState]
}

type remoteState struct {
	r     runstatus.Remote
	agent string
	at    time.Time
}

func (n *remoteNode) Name() string { return n.name }
func (n *remoteNode) Target() runstatus.Target {
	return runstatus.Target{Action: "show-remotes", Remote: n.name}
}
func (*remoteNode) Below() []Node { return nil }

func (n *remoteNode) Problems() []problem.Problem {
	st := n.state.Load()
	if st.r.Down() {
		what, fix := runstatus.RemoteDown(st.r, st.at), runstatus.RemoteFix(st.r)
		if st.r.Problem != "" {
			what = said.T(what, ": "+st.r.Problem)
		}
		if st.agent != "" && st.r.State == runstatus.RemoteUnreachable {
			fix = said.T(st.agent+"; ", fix)
		}
		return []problem.Problem{{What: what, Fix: fix, Severity: problem.Error}}
	}
	var out []problem.Problem
	if st.r.Problem != "" {
		out = append(out, problem.Problem{What: said.T(n.name + ": " + st.r.Problem), Severity: problem.Attention})
	}
	for _, why := range st.r.Reasons {
		why = runstatus.OnRemote(n.name, why)
		p := problem.Problem{What: said.T(why.Text), Fix: said.T(why.Detail), Severity: problem.Attention, Setup: why.Setup, Opens: why.Target}
		if why.Health == runstatus.HealthError {
			p.Severity = problem.Error
		}
		out = append(out, p)
	}
	if st.r.Health == runstatus.HealthError && problem.Errors(out) == nil {
		out = append([]problem.Problem{{What: said.T(n.name + " has a problem"), Severity: problem.Error}}, out...)
	}
	return out
}

func (a *App) judgement(g *graph, f *runstatus.Facts, waiting []runstatus.Waiting, now time.Time) (*appNode, []runstatus.Entry, error) {
	all, broken, err := a.Runnables()
	if err != nil {
		return nil, nil, err
	}
	defer g.forgetUnused()
	top := g.app()
	top.state.Store(a.coreState(g.schedulerProblem(), waiting, top.streams))
	if len(top.gatherers) == 0 {
		_ = readBackend(context.Background(), a, top)
	}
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
	top.below = append(top.below, g.mcpConnection())
	for _, name := range g.closedApps() {
		top.below = append(top.below, g.object(ExternalApp{name}))
	}
	for _, r := range g.remoteStates() {
		n := &remoteNode{name: r.Name}
		r.Destination = a.Config.Remotes[r.Name].Destination
		n.state.Store(&remoteState{r, a.AgentProblem(), now})
		top.below = append(top.below, n)
	}
	return top, entries, nil
}

func (g *graph) hookNamed(name string) (*Hook, error) {
	if h := g.hook(name); h != nil {
		return h, nil
	}
	x, err := g.automationNamed(name)
	if err != nil {
		return nil, err
	}
	return x.hook, nil
}

func (g *graph) hook(name string) *Hook {
	for _, h := range g.top().gatherers {
		if h.Name == name {
			return h
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if x, ok := g.kept[automationKey(name)].(*automation); ok && x.hook.defined() {
		return x.hook
	}
	return nil
}
