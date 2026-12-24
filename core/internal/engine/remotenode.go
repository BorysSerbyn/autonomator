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
	"github.com/BorysSerbyn/autonomator/core/internal/words"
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
	elements
	name       string
	g          *graph
	definition atomic.Pointer[config.RemoteCore]
	writing    sync.Mutex
	state      atomic.Pointer[remoteState]
}

type remoteState struct {
	followed            Followed
	refusedWithoutAgent bool
	notes               notifications.File
}

func newRemoteNode(name string) *remoteNode {
	n := &remoteNode{name: name}
	n.state.Store(n.unheard())
	return n
}

func (n *remoteNode) unheard() *remoteState {
	return &remoteState{followed: Followed{Remote: runstatus.Remote{Name: n.name, State: runstatus.RemoteUnknown}}}
}

func (n *remoteNode) present() bool     { return n.definition.Load() != nil }
func (*remoteNode) needs() Dependencies { return nil }

func (n *remoteNode) joined(g *graph) { n.g = g }

func (n *remoteNode) def() config.RemoteCore {
	if def := n.definition.Load(); def != nil {
		return *def
	}
	return config.RemoteCore{}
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

func (n *remoteNode) followed() Followed {
	f := n.state.Load().followed
	def := n.def()
	f.Destination, f.Command = def.Destination, def.Command
	return f
}

func (n *remoteNode) notes() *notifications.File {
	return &notifications.File{Notifications: slices.Clone(n.state.Load().notes.Notifications)}
}

func (n *remoteNode) Name() string { return n.name }
func (n *remoteNode) Target() runstatus.Target {
	return runstatus.Target{Action: "show-remotes", Remote: n.name}
}

func (n *remoteNode) theirs() *runstatus.Status {
	f := n.state.Load().followed
	if f.Down() || f.Status == nil || len(f.Status.Nodes) == 0 {
		return nil
	}
	return f.Status
}

func (n *remoteNode) Below() []statustree.Node {
	if s := n.theirs(); s != nil {
		return theirTree(n.name, s)
	}
	return nil
}

func (n *remoteNode) Judgement() *statustree.Judgement {
	if s := n.theirs(); s != nil {
		return &statustree.Judgement{Status: s.Head().Status, Passes: slices.Concat(n.Verdict().Problems, n.TendingProblems())}
	}
	return nil
}

const remoteKey = "remote:"

func (n *remoteNode) Key() string { return remoteKey + n.name }

func (n *remoteNode) remote() runstatus.Remote {
	r := n.state.Load().followed.Remote
	r.Destination = n.def().Destination
	return r
}

func (n *remoteNode) Verdict() statustree.Verdict {
	if r := n.remote(); r.Down() {
		why := cmp.Or(strings.TrimPrefix(r.Problem, serve.ErrUnreachable.Error()+": "), string(r.State))
		return statustree.Verdict{Problems: []problem.Problem{{What: remoteDown(r, why, time.Now()), Fix: remoteFix(r, n.state.Load().refusedWithoutAgent), Severity: problem.Error, Quiet: true}}}
	}
	var v statustree.Verdict
	for _, why := range n.theirs().Head().Problems {
		v.Problems = append(v.Problems, theirProblem(n.name, why))
	}
	return v
}

func remoteDown(r runstatus.Remote, why string, now time.Time) said.Text {
	return said.F("can't reach %s (since %s): %s", r.Name, words.Soon(r.Since, now), why)
}

func remoteFix(r runstatus.Remote, refusedWithoutAgent bool) said.Text {
	switch {
	case r.State == runstatus.RemoteIncompatible:
		return said.T("update " + product.Name + " here or on " + r.Name + ", so both speak the same protocol")
	case refusedWithoutAgent:
		return said.T("the daemon has no SSH agent (SSH_AUTH_SOCK isn't set where it runs), so its ssh can't use a key with a passphrase: set SSH_AUTH_SOCK where the daemon starts and restart it (`",
			said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`), or give `ssh "+r.Destination+"` a key without a passphrase")
	}
	return said.T("run `ssh "+r.Destination+"` yourself to see why, then `", said.Cmd("remotes", "check", r.Name), "`")
}
