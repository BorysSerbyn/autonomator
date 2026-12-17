package engine

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type Followed struct {
	runstatus.Remote
	Hello  *serve.Hello               `json:"hello,omitempty"`
	Status *runstatus.Status          `json:"status,omitempty"`
	Rows   map[string]json.RawMessage `json:"rows,omitempty"`
}

func (f Followed) ReadOnly() bool { return f.Hello != nil && f.Hello.ReadOnlyKey }

type remoteNode struct {
	name    string
	writing sync.Mutex
	state   atomic.Pointer[remoteState]
}

type remoteState struct {
	followed Followed
	notes    notifications.File
	agent    string
}

func newRemoteNode(r runstatus.Remote, agent string) *remoteNode {
	n := &remoteNode{name: r.Name}
	n.state.Store(&remoteState{followed: Followed{Remote: r}, agent: agent})
	return n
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
	f.Remote = runstatus.Normalized(f.Remote)
	if ps := n.Problems(); len(ps) > 0 {
		f.Text = append(problem.Errors(ps), ps...)[0].What.String()
	}
	return f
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
	st := n.state.Load()
	r := st.followed.Remote
	if r.Down() {
		what, fix := runstatus.RemoteDown(r, time.Now()), runstatus.RemoteFix(r)
		if r.Problem != "" {
			what = said.T(what, ": "+r.Problem)
		}
		if st.agent != "" && r.State == runstatus.RemoteUnreachable {
			fix = said.T(st.agent+"; ", fix)
		}
		return []problem.Problem{{What: what, Fix: fix, Severity: problem.Error}}
	}
	var out []problem.Problem
	for _, why := range r.Reasons {
		why = runstatus.OnRemote(n.name, why)
		p := problem.Problem{What: said.T(why.Text), Fix: said.T(why.Detail), Severity: problem.Attention, Setup: why.Setup, Opens: why.Target}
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
