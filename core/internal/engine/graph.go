package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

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
func (b brokenHook) Key() string { return automationKey(b.b.Name) }

func (b brokenHook) Name() string { return b.b.Name }
func (b brokenHook) Target() runstatus.Target {
	return runstatus.Target{Hook: b.b.Name, Section: b.b.stored.Section}.Aimed("")
}
func (b brokenHook) Problems() []problem.Problem {
	return []problem.Problem{{What: said.T(b.b.Name+" doesn't load: ", said.TextOf(b.b.Err)), Severity: problem.Error, Fix: said.T("fix the file, or `", said.Cmd(Hooks.Name(), "delete", b.b.Name), "`")}}
}

type judgement struct {
	top     *appNode
	waiting []runstatus.Waiting
	entries map[Node][]runstatus.Entry
	remotes map[Node]runstatus.Remote
}

func (a *App) judgement(g *graph, now time.Time) (judgement, error) {
	all, broken, err := a.Runnables()
	if err != nil {
		return judgement{}, err
	}
	j := judgement{top: g.top(), entries: map[Node][]runstatus.Entry{}, remotes: map[Node]runstatus.Remote{}}
	j.waiting = waitingIn(j.top.read())
	j.top.state.Store(a.coreState(g.daemonProblem(), j.waiting, g.ownStreams()))
	var below []Node
	for _, b := range broken {
		n := brokenHook{b: b}
		p := n.Problems()[0]
		below = append(below, n)
		j.entries[n] = []runstatus.Entry{{Name: b.Name, Shown: runstatus.Shown{Section: b.stored.Section}, Enabled: true,
			Health: runstatus.HealthError, Summary: p.What.String(), Target: n.Target(), Problems: []runstatus.Problem{{Text: p.What.String(), Fix: p.Fix.String()}}}}
	}
	for _, x := range all {
		rd := g.assess(x)
		below = append(below, rd.node)
		j.entries[rd.node] = []runstatus.Entry{a.entryOf(x, rd, now)}
	}
	for _, n := range j.top.owned {
		below = append(below, n)
	}
	for _, name := range g.closedApps() {
		below = append(below, g.object(ExternalApp{name}))
	}
	for _, n := range installed[*remoteNode](g) {
		below = append(below, n)
		f := n.followed()
		j.remotes[n] = f.Remote
		if f.Status != nil {
			for _, e := range f.Status.Entries {
				j.entries[n] = append(j.entries[n], e.OnRemote(f.Name, f.State == runstatus.RemoteConnected))
			}
		}
	}
	j.top.below = below
	return j, nil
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
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.stream)
	}
	return out
}

func (g *graph) ownHooks() []*Hook {
	var out []*Hook
	for _, n := range g.top().owned {
		out = append(out, n.ownHook())
	}
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.hook)
	}
	return out
}
