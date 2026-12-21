package engine

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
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
	g       *graph
	agent   *sshAgent
	stream  streams.Run
	writing sync.Mutex
	state   atomic.Pointer[remoteState]
}

type remoteState struct {
	followed Followed
	notes    notifications.File
}

func newRemoteNode(name string) *remoteNode {
	n := &remoteNode{name: name}
	n.state.Store(&remoteState{followed: Followed{Remote: runstatus.Remote{Name: name, State: runstatus.RemoteUnknown}}})
	return n
}

func (n *remoteNode) joined(g *graph) { n.g = g }

func (n *remoteNode) def() config.RemoteCore {
	if n.g == nil {
		return config.RemoteCore{}
	}
	return n.g.app.remotes()[n.name]
}

func (g *graph) remoteNode(name string) *remoteNode {
	for _, n := range installed[*remoteNode](g) {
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
	st.notes.Notifications = slices.Clone(st.notes.Notifications)
	write(&st)
	n.state.Store(&st)
}

func (n *remoteNode) followed() Followed { return n.followedWith(statustree.ProblemsBelow(n)) }

func (n *remoteNode) followedWith(ps []problem.Problem) Followed {
	f := n.state.Load().followed
	def := n.def()
	f.Destination, f.Command, f.Agent = def.Destination, def.Command, n.agent.problem()
	if len(ps) > 0 {
		f.Text = append(problem.Errors(ps), ps...)[0].What.String()
	}
	return f
}

func (n *remoteNode) Shows(t *statustree.Tree) runstatus.Status {
	f := n.followedWith(t.ProblemsBelow(n))
	s := runstatus.Status{Remotes: []runstatus.Remote{f.Remote}, PendingAcknowledgements: len(n.state.Load().notes.Waiting())}
	if f.Status != nil {
		for _, e := range f.Status.Entries {
			s.Entries = append(s.Entries, e.OnRemote(f.Name, f.State == runstatus.RemoteConnected))
		}
	}
	return s
}

type sshAgent struct {
	missing atomic.Pointer[stamped[string]]
}

func (*sshAgent) Name() string                { return "SSH agent" }
func (n *sshAgent) Key() string               { return n.Name() }
func (*sshAgent) Target() runstatus.Target    { return runstatus.Target{Action: "show-remotes"} }
func (*sshAgent) Below() []statustree.Node    { return nil }
func (*sshAgent) Notifies() bool              { return false }
func (*sshAgent) Verdict() statustree.Verdict { return statustree.Verdict{} }

type agentOffer struct{ missing string }

func (n *sshAgent) problem() string {
	if n == nil {
		return ""
	}
	if p := n.missing.Load(); p != nil {
		return p.Value
	}
	return ""
}

func (n *sshAgent) Offers() any {
	if p := n.problem(); p != "" {
		return agentOffer{p}
	}
	return nil
}

func (n *remoteNode) notes() *notifications.File {
	return &notifications.File{Notifications: slices.Clone(n.state.Load().notes.Notifications)}
}

func (n *remoteNode) Name() string { return n.name }
func (n *remoteNode) Target() runstatus.Target {
	return runstatus.Target{Action: "show-remotes", Remote: n.name}
}
func (n *remoteNode) Below() []statustree.Node {
	if n.agent == nil {
		return nil
	}
	return []statustree.Node{n.agent}
}

const remoteKey = "remote:"

func (n *remoteNode) Key() string  { return remoteKey + n.name }
func (*remoteNode) Notifies() bool { return false }

func (n *remoteNode) remote() runstatus.Remote {
	r := n.state.Load().followed.Remote
	r.Destination = n.def().Destination
	return r
}

func (n *remoteNode) Combined(offered []any) []problem.Problem {
	r := n.remote()
	if !r.Down() {
		return nil
	}
	fix := remoteFix(r)
	for _, o := range offered {
		if agent, ok := o.(agentOffer); ok && agent.missing != "" && r.State == runstatus.RemoteUnreachable {
			fix = said.T(agent.missing+"; ", fix)
		}
	}
	why := cmp.Or(strings.TrimPrefix(r.Problem, serve.ErrUnreachable.Error()+": "), string(r.State))
	return []problem.Problem{{What: remoteDown(r, why, time.Now()), Fix: fix, Severity: problem.Error}}
}

func (n *remoteNode) Verdict() statustree.Verdict {
	f := n.state.Load().followed
	if n.remote().Down() || f.Status == nil {
		return statustree.Verdict{}
	}
	var out []problem.Problem
	for _, why := range f.Status.Reasons {
		why = runstatus.OnRemote(n.name, why)
		p := problem.Problem{What: said.T(why.Text), Fix: said.T(why.Fix), Severity: problem.Attention, Opens: why.Target}
		if why.Health == runstatus.HealthError {
			p.Severity = problem.Error
		}
		out = append(out, p)
	}
	if f.Status.Health == runstatus.HealthError && problem.Errors(out) == nil {
		out = append([]problem.Problem{{What: said.T(n.name + " has a problem"), Severity: problem.Error}}, out...)
	}
	return statustree.Verdict{Problems: out}
}

func remoteDown(r runstatus.Remote, why string, now time.Time) said.Text {
	return said.F("can't reach %s (since %s): %s", r.Name, words.Soon(r.Since, now), why)
}

func remoteFix(r runstatus.Remote) said.Text {
	if r.State == runstatus.RemoteIncompatible {
		return said.T("update " + product.Name + " here or on " + r.Name + ", so both speak the same protocol")
	}
	return said.T("run `ssh "+r.Destination+"` yourself to see why, then `", said.Cmd("remotes", "check", r.Name), "`")
}
