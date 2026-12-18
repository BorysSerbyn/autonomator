package engine

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type Followed struct {
	runstatus.Remote
	Hello  *serve.Hello               `json:"hello,omitempty"`
	Status *runstatus.Status          `json:"status,omitempty"`
	Rows   map[string]json.RawMessage `json:"rows,omitempty"`
	Agent  string                     `json:"agent,omitempty"`
}

func (f Followed) ReadOnly() bool { return f.Hello != nil && f.Hello.ReadOnlyKey }

type remoteNode struct {
	name    string
	agent   atomic.Pointer[string]
	hook    *Hook
	stream  streams.Run
	writing sync.Mutex
	state   atomic.Pointer[remoteState]
}

type remoteState struct {
	followed Followed
	notes    notifications.File
}

func newRemoteNode(name string, def config.RemoteCore) *remoteNode {
	n := &remoteNode{name: name}
	r := runstatus.Remote{Name: name, Destination: def.Destination, Command: def.Command, State: runstatus.RemoteUnknown}
	n.state.Store(&remoteState{followed: Followed{Remote: r}})
	return n
}

func (g *graph) remoteNodes() []*remoteNode {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []*remoteNode
	for key, n := range g.kept {
		if r, ok := n.(*remoteNode); ok && g.installed[key] {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b *remoteNode) int { return strings.Compare(a.name, b.name) })
	return out
}

func (g *graph) remoteNode(name string) *remoteNode {
	for _, n := range g.remoteNodes() {
		if n.name == name {
			return n
		}
	}
	return nil
}

func (n *remoteNode) change(write func(*remoteState)) {
	n.writing.Lock()
	defer n.writing.Unlock()
	st := *n.state.Load()
	st.notes.Notifications = append([]notifications.Notification(nil), st.notes.Notifications...)
	write(&st)
	n.state.Store(&st)
}

func (n *remoteNode) followed() Followed {
	f := n.state.Load().followed
	f.Remote, f.Agent = runstatus.Normalized(f.Remote), n.agentProblem()
	if ps := n.Problems(); len(ps) > 0 {
		f.Text = append(problem.Errors(ps), ps...)[0].What.String()
	}
	return f
}

func (n *remoteNode) agentProblem() string {
	if p := n.agent.Load(); p != nil {
		return *p
	}
	return ""
}

func (g *graph) readSSHAgent() {
	p := remote.AgentProblem()
	if p != "" {
		p = "in the daemon, " + p
	}
	for _, n := range g.remoteNodes() {
		n.agent.Store(&p)
	}
}

func (n *remoteNode) notes() *notifications.File {
	return &notifications.File{Notifications: append([]notifications.Notification(nil), n.state.Load().notes.Notifications...)}
}

func (n *remoteNode) Name() string { return n.name }
func (n *remoteNode) Target() runstatus.Target {
	return runstatus.Target{Action: "show-remotes", Remote: n.name}
}
func (*remoteNode) Below() []Node { return nil }

func (n *remoteNode) Problems() []problem.Problem {
	r := n.state.Load().followed.Remote
	if run := n.hook.LastRun(); run != nil && run.Outcome == runstatus.OutcomeFailed {
		fix := runstatus.RemoteFix(r)
		if agent := n.agentProblem(); agent != "" && r.State == runstatus.RemoteUnreachable {
			fix = said.T(agent+"; ", fix)
		}
		return []problem.Problem{{What: runstatus.RemoteDown(r, run.Reason, time.Now()), Fix: fix, Severity: problem.Error}}
	}
	var out []problem.Problem
	for _, why := range r.Reasons {
		why = runstatus.OnRemote(n.name, why)
		p := problem.Problem{What: said.T(why.Text), Fix: said.T(why.Detail), Severity: problem.Attention, Opens: why.Target}
		if why.Health == runstatus.HealthError {
			p.Severity = problem.Error
		}
		out = append(out, p)
	}
	if r.Health == runstatus.HealthError && problem.Errors(out) == nil {
		out = append([]problem.Problem{{What: said.T(n.name + " has a problem"), Severity: problem.Error}}, out...)
	}
	return out
}
