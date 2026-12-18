package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const FollowCommand = "follow"

func (g *graph) holdRemotes() {
	a := g.current()
	otherApps := a.remoteOtherApps()
	for name, def := range a.Config.Remotes {
		args := []string{FollowCommand, def.Destination, def.Command}
		if otherApps {
			args = append(args, "--other-apps")
		}
		g.hold(strings.Join(append([]string{"remote", name}, args...), "\x00"), func() Node {
			n := newRemoteNode(name, def)
			n.stream = ownStream(a.Layout, "follow "+name, args...)
			n.hook = newHook("reach "+name, Trigger{On: &hooks.On{Stream: n.stream.Stream.Name}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, hearing{n}, false)
			return n
		})
	}
}

func Follow(ctx context.Context, w io.Writer, destination, command string, otherApps bool) error {
	return remote.Follow(ctx, w, RemoteTransport(config.RemoteCore{Destination: destination, Command: command}, true), otherApps)
}

type hearing struct{ n *remoteNode }

func (h hearing) Run(_ context.Context, a *App, d dispatch.Due, _ func(runstatus.Run)) *runstatus.Run {
	started, keep := time.Now(), notificationKeep(a.Layout)
	for _, ev := range d.Occurrence.Observed() {
		var heard remote.Heard
		if raw, err := json.Marshal(ev.Data); err == nil && json.Unmarshal(raw, &heard) == nil {
			h.hear(heard, keep, ev.At)
		}
	}
	return new(runOutcome(started, time.Now(), nil, h.unreachable()))
}

func (hearing) Missed(*App, dispatch.Due, time.Duration) {}

func (h hearing) hear(heard remote.Heard, keep notifications.Keep, at time.Time) {
	h.n.change(func(st *remoteState) {
		f := &st.followed
		switch heard.Type {
		case "replay":
			for i := range heard.Replay {
				heard.Replay[i].DeliveredAt = &at
			}
			st.notes.Upsert(heard.Replay, keep, at)
		case "notification":
			if heard.Notification != nil {
				one := *heard.Notification
				one.DeliveredAt = nil
				st.notes.Upsert([]notifications.Notification{one}, keep, at)
			}
		case "rows":
			if heard.Rows != nil {
				f.Rows = heard.Rows
			}
		case "status":
			if heard.Status != nil {
				f.Status, f.Health, f.Reasons = heard.Status, heard.Status.Health, heard.Status.Reasons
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
}

func (h hearing) unreachable() error {
	if f := h.n.state.Load().followed; f.Down() {
		return errors.New(cmp.Or(strings.TrimPrefix(f.Problem, serve.ErrUnreachable.Error()+": "), string(f.State)))
	}
	return nil
}
