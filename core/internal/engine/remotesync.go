package engine

import (
	"context"
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type remoteKeeper struct {
	keep    notifications.Keep
	agent   string
	kept    map[string]*keptRemote
	nodes   func([]*remoteNode)
	changed func()
}

type keptRemote struct {
	cfg       config.RemoteCore
	otherApps bool
	cancel    context.CancelFunc
	done      chan struct{}
	node      *remoteNode
}

func newRemoteKeeper(keep notifications.Keep, agent string, nodes func([]*remoteNode), changed func()) *remoteKeeper {
	return &remoteKeeper{keep: keep, agent: agent, kept: map[string]*keptRemote{}, nodes: nodes, changed: changed}
}

func (k *remoteKeeper) sync(ctx context.Context, remotes map[string]config.RemoteCore, otherApps bool) {
	changed := false
	for name, r := range k.kept {
		if cfg, ok := remotes[name]; ok && cfg == r.cfg && otherApps == r.otherApps {
			continue
		}
		r.cancel()
		<-r.done
		delete(k.kept, name)
		changed = true
	}
	for name, cfg := range remotes {
		if _, ok := k.kept[name]; !ok {
			k.start(ctx, name, cfg, otherApps)
			changed = true
		}
	}
	if !changed {
		return
	}
	var nodes []*remoteNode
	for _, name := range slices.Sorted(maps.Keys(k.kept)) {
		nodes = append(nodes, k.kept[name].node)
	}
	k.nodes(nodes)
	k.changed()
}

func (k *remoteKeeper) stop() {
	for _, r := range k.kept {
		r.cancel()
		<-r.done
	}
}

func (k *remoteKeeper) start(ctx context.Context, name string, cfg config.RemoteCore, otherApps bool) {
	ctx, cancel := context.WithCancel(ctx)
	n := newRemoteNode(runstatus.Remote{Name: name, Destination: cfg.Destination, Command: cfg.Command, State: runstatus.RemoteUnknown}, k.agent)
	k.kept[name] = &keptRemote{cfg: cfg, otherApps: otherApps, cancel: cancel, done: make(chan struct{}), node: n}
	link := remote.NewLink(RemoteTransport(cfg, true), otherApps,
		func(s remote.LinkState) { k.linked(n, s) },
		func(m remote.Message) { k.heard(n, m) })
	done := k.kept[name].done
	go func() { link.Run(ctx); close(done) }()
}

func (k *remoteKeeper) linked(n *remoteNode, s remote.LinkState) {
	now, state := time.Now(), runstatus.RemoteState(s.State)
	k.update(n, false, func(st *remoteState) {
		f := &st.followed
		if f.State != state {
			f.Since = now
			logf("remote %s: %s %s", f.Name, state, s.Problem)
		}
		f.State, f.Problem = state, s.Problem
		if s.Hello != nil {
			f.Hello, f.App, f.Version = s.Hello, otherApp(*s.Hello), s.Hello.Version
		}
		if state == runstatus.RemoteConnected {
			f.LastSeen = &now
		}
	})
}

func (k *remoteKeeper) heard(n *remoteNode, m remote.Message) {
	now := time.Now()
	k.update(n, m.Type == "status", func(st *remoteState) {
		f := &st.followed
		f.LastSeen = &now
		switch {
		case m.Type == "replay":
			for i := range m.Replay {
				m.Replay[i].DeliveredAt = &now
			}
			st.notes.Upsert(m.Replay, k.keep, now)
		case m.Type == "notification" && m.Notification != nil:
			one := *m.Notification
			one.DeliveredAt = nil
			st.notes.Upsert([]notifications.Notification{one}, k.keep, now)
		case m.Type == "rows" && m.Rows != nil:
			f.Rows = m.Rows
		case m.Type == "status" && m.Status != nil:
			f.Status, f.Health, f.Reasons = m.Status, m.Status.Health, m.Status.Reasons
		}
	})
}

func (k *remoteKeeper) update(n *remoteNode, told bool, write func(*remoteState)) {
	was := runstatus.Normalized(n.state.Load().followed.Remote)
	n.change(write)
	if told || !reflect.DeepEqual(was, runstatus.Normalized(n.state.Load().followed.Remote)) {
		k.changed()
	}
}

func recordAgentProblem(l Layout) string {
	path := l.SSHAgentProblem()
	if p := remote.AgentProblem(); p != "" {
		p = "in the daemon, " + p
		if err := atomicfile.Write(path, []byte(p)); err != nil {
			logf("ssh agent: %v", err)
		}
		return p
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		logf("ssh agent: %v", err)
	}
	return ""
}

func (a *App) AgentProblem() string {
	b, _ := os.ReadFile(a.Layout.SSHAgentProblem())
	return string(b)
}

func (a *App) ChangeFollowed(f Followed, notes ...notifications.Notification) error {
	return a.own(func(g *graph) error {
		for _, n := range g.remoteNodes() {
			if n.name == f.Name {
				n.change(func(st *remoteState) { st.followed, st.notes = f, notifications.File{Notifications: notes} })
				return nil
			}
		}
		return errors.New("no remote " + f.Name + " followed yet")
	})
}
