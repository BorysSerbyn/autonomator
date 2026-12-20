package engine

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (g *graph) holdRemotes(d definitions) {
	otherApps := g.app.remoteOtherApps()
	var agent *sshAgent
	if len(d.remotes) > 0 {
		agent = g.hold(&sshAgent{}).(*sshAgent)
		g.hold(g.sensor(checkingSSHAgent, every(clock.TickInterval), readSSHAgent))
	}
	for name, def := range d.remotes {
		n := newRemoteNode(name, def)
		n.agent = agent
		n.stream = ownStream("follow "+name, func(ctx context.Context, _ string, w io.Writer) error {
			return remote.Follow(ctx, w, RemoteTransport(def, true), otherApps)
		})
		n.stream.Key = strings.Join([]string{def.Destination, def.Command, strconv.FormatBool(otherApps)}, "\x00")
		reach := g.sensor(reachingPrefix+name, onStream(n.stream.Stream.Name), func(_ context.Context, _ *App, d dispatch.Due) ([]Mutation, error) {
			var heard []Mutation
			for _, ev := range d.Occurrence.Observed() {
				var h remote.Heard
				if raw, err := json.Marshal(ev.Data); err == nil && json.Unmarshal(raw, &h) == nil {
					heard = append(heard, &remoteHeard{Name: name, Heard: h, At: ev.At})
				}
			}
			return heard, nil
		})
		if kept, ok := known(g, n); ok && kept.stream.Key != n.stream.Key {
			g.mu.Lock()
			g.drop(n.Key())
			g.mu.Unlock()
		}
		g.hold(n)
		g.hold(reach)
	}
}

const (
	reachingPrefix   = "reach "
	checkingSSHAgent = "check the SSH agent"
)

type remoteHeard struct {
	Name  string
	Heard remote.Heard
	At    time.Time
}

func (c *remoteHeard) changed(g *graph) []statustree.Node {
	if n := g.remoteNode(c.Name); n != nil {
		return []statustree.Node{n}
	}
	return nil
}

func (c *remoteHeard) apply(g *graph) error {
	n := g.remoteNode(c.Name)
	if n == nil {
		return nil
	}
	heard, keep, at := c.Heard, g.app.notificationRetention(), c.At
	n.change(func(st *remoteState) {
		f := &st.followed
		switch heard.Type {
		case "replay":
			st.notes.Replayed(heard.Replay, keep, at)
		case "notification":
			if heard.Notification != nil {
				st.notes.Heard(*heard.Notification, keep, at)
			}
		case "rows":
			if heard.Rows != nil {
				f.Rows = heard.Rows
			}
		case "status":
			if heard.Status != nil {
				f.Status = heard.Status
			}
		default:
			state := runstatus.RemoteState(heard.Type)
			if f.State != state {
				f.Since = at
				logf("remote %s: %s %s", f.Name, state, heard.Problem)
			}
			f.State, f.Problem = state, words.Clip(heard.Problem, words.LineCap)
			if heard.Hello != nil {
				f.Hello, f.App, f.Version = heard.Hello, otherApp(*heard.Hello), heard.Hello.Version
			}
		}
	})
	return nil
}

const sshAgentEvery = 5 * time.Minute

func readSSHAgent(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	n, kept := known(a.graph, &sshAgent{})
	if now := time.Now(); kept && (byHand(d) || n.missing.Load().due(now, sshAgentEvery, "")) {
		p := remote.AgentProblem()
		if p != "" {
			p = "in the daemon, " + p
		}
		return []Mutation{stampedOn(n, &n.missing, p, "", now)}, nil
	}
	return nil, nil
}
