package engine

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type Followed struct {
	runstatus.Remote
	Failure string                     `json:"failure,omitempty"`
	Hello   *serve.Hello               `json:"hello,omitempty"`
	Status  *runstatus.Status          `json:"status,omitempty"`
	Rows    map[string]json.RawMessage `json:"rows,omitempty"`
}

func (f Followed) ReadOnly() bool { return f.Hello != nil && f.Hello.ReadOnlyKey }

type remoteDefinition struct{ remote.Definition }

func (*remoteDefinition) Section() string { return Remotes.section() }

type remoteStore struct{ place }

func (s *remoteStore) names(l Layout) ([]string, error) { return remote.Names(s.dir(l)) }

func (s *remoteStore) onDisk(l Layout) func(name string) (string, error) {
	return func(name string) (string, error) { return remote.OnDisk(s.dir(l), name) }
}

func (s *remoteStore) file(l Layout, name string) string { return remote.Path(s.dir(l), name) }

func (s *remoteStore) read(l Layout, name string) (Definition, error) {
	d, err := remote.ReadIn(s.dir(l), name)
	if err != nil {
		return nil, err
	}
	return &remoteDefinition{d}, nil
}

func (s *remoteStore) remove(l Layout, name string) error { return remote.Delete(s.dir(l), name) }

func (s *remoteStore) node(name string) definedByFile { return newRemoteNode(name) }

type remoteNode struct {
	fromFileWith[remoteDefinition, *remoteDefinition]
	state atomic.Pointer[remoteState]
}

type remoteState struct {
	followed            Followed
	refusedWithoutAgent bool
	replaced            bool
	notes               notifications.File
}

func newRemoteNode(name string) *remoteNode {
	n := &remoteNode{}
	n.store, n.name = Remotes, name
	n.state.Store(n.unheard())
	return n
}

func (n *remoteNode) unheard() *remoteState {
	return &remoteState{followed: Followed{Remote: runstatus.Remote{Name: n.name, State: runstatus.RemoteUnknown}}}
}

func (n *remoteNode) at() (at remote.Address, loads bool) {
	if def := n.definition.Load(); def != nil {
		return def.Address, true
	}
	return at, false
}

func (n *remoteNode) take(x Definition, why *unloaded) bool {
	was, _ := n.at()
	moved := n.fromFileWith.take(x, why)
	if at, _ := n.at(); at != was {
		n.change(func(st *remoteState) { *st = *n.unheard() })
	}
	return moved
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
	st := *n.state.Load()
	st.notes.Notifications = slices.Clone(st.notes.Notifications)
	write(&st)
	n.state.Store(&st)
}

func (n *remoteNode) followed() Followed {
	f := n.state.Load().followed
	f.Remote = n.remote()
	return f
}

func (n *remoteNode) notes() *notifications.File {
	return &notifications.File{Notifications: slices.Clone(n.state.Load().notes.Notifications)}
}

func (n *remoteNode) Target() runstatus.Target { return amongRemotes(n.name) }

func amongRemotes(name string) runstatus.Target {
	return runstatus.Target{Action: "show-remotes", Remote: name}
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
		return &statustree.Judgement{Status: s.Head().Status, Passes: statustree.ProblemsOf(n)}
	}
	return nil
}

const remoteKey = "remote:"

func (n *remoteNode) Key() string { return remoteKey + n.name }

func (n *remoteNode) listed() runstatus.Remote {
	r := n.remote()
	r.Problems = problem.Reasons(statustree.Reaching(n))
	return r
}

func (n *remoteNode) remote() runstatus.Remote {
	r := n.state.Load().followed.Remote
	r.Description, r.Destination, r.Command = "", "", ""
	if def := n.definition.Load(); def != nil {
		r.Description, r.Destination, r.Command = def.Description(), def.Destination, def.Command
	}
	return r
}

func (n *remoteNode) Verdict() statustree.Verdict {
	if p := n.notLoading(true); p != nil {
		p.What = said.T("the remote "+n.name+" ", p.What)
		return statustree.Verdict{Problems: []problem.Problem{*p}}
	}
	if r := n.remote(); r.Down() {
		st := n.state.Load()
		return statustree.Verdict{Problems: []problem.Problem{remoteDown(r, st.followed.Failure, st.refusedWithoutAgent)}}
	}
	var v statustree.Verdict
	for _, why := range n.theirs().Head().Problems {
		v.Problems = append(v.Problems, theirProblem(n.name, why))
	}
	return v
}

func remoteDown(r runstatus.Remote, failure string, refusedWithoutAgent bool) problem.Problem {
	why := cmp.Or(strings.TrimPrefix(failure, serve.ErrUnreachable.Error()+": "), string(r.State))
	return problem.Problem{What: said.F("can't reach %s (since %s): %s", r.Name, words.Soon(r.Since, time.Now()), why),
		Fix: remoteFix(r, refusedWithoutAgent), Severity: problem.Error, Quiet: true, Opens: amongRemotes(r.Name)}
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
