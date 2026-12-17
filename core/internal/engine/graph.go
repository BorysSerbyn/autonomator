package engine

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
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
	release atomic.Pointer[update.Reading]
	woke    atomic.Pointer[time.Time]
	coreNotes
	below               []Node
	paused              []*automation
	owned               []hookOwner
	checkingPermissions *Hook
	readingLoginPath    *Hook
	chores              []*Hook
	streams             []streams.Run
}

func (g *graph) top() *appNode { return g.hold(appKey, func() Node { return &appNode{} }).(*appNode) }

type coreState struct {
	daemonProblem  said.Text
	migration      error
	leftAsIs       []string
	secrets        []problem.Problem
	waiting        []runstatus.Waiting
	streamsFailing []said.Text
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
	if !st.daemonProblem.IsZero() {
		add(said.T("the daemon can't work: ", st.daemonProblem), said.Text{}, problem.Error, false)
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
	for _, h := range n.chores {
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
	st := &coreState{daemonProblem: problem, migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(),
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

func (a *App) judgement(g *graph, f *runstatus.Facts, waiting []runstatus.Waiting, now time.Time) (*appNode, []runstatus.Entry, error) {
	all, broken, err := a.Runnables()
	if err != nil {
		return nil, nil, err
	}
	defer g.forgetUnused()
	top := g.app()
	top.state.Store(a.coreState(g.daemonProblem(), waiting, g.ownStreams()))
	if len(top.owned) == 0 {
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
	for _, n := range top.owned {
		top.below = append(top.below, n)
	}
	top.below = append(top.below, g.mcpConnection())
	for _, name := range g.closedApps() {
		top.below = append(top.below, g.object(ExternalApp{name}))
	}
	for _, n := range g.remoteNodes() {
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
	for _, h := range g.ownHooks() {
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

func (g *graph) ownStreams() []streams.Run {
	out := slices.Clone(g.top().streams)
	for _, n := range g.remoteNodes() {
		out = append(out, n.stream)
	}
	return out
}

func (g *graph) ownHooks() []*Hook {
	out := slices.Clone(g.top().chores)
	for _, n := range g.top().owned {
		out = append(out, n.ownHook())
	}
	for _, n := range g.remoteNodes() {
		out = append(out, n.hook)
	}
	return out
}
