package engine

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (n *remoteNode) following() string { return "follow " + n.name }

type session struct {
	at        remote.Address
	otherApps bool
}

func (n *remoteNode) follows(set evaluating.Input[settings.Values]) source {
	return reads(evaluating.Of2(&n.definition, set, func(def *remoteDefinition, set settings.Values) (is session) {
		if def != nil {
			is = session{def.Address, set.Bool(OtherAppsSetting)}
		}
		return is
	}), func(is session) streams.Lines {
		return func(ctx context.Context, _ string, w io.Writer) error {
			return remote.Follow(ctx, w, RemoteTransport(is.at, true), is.otherApps)
		}
	})
}

func (n *remoteNode) hear(_ context.Context, a *App, by sequencer.Fired) (ownChange[*remoteNode], error) {
	var heard []remoteHeard
	for _, ev := range eachObserved(by) {
		var h remote.Heard
		if raw, err := json.Marshal(ev.Data); err == nil && json.Unmarshal(raw, &h) == nil {
			heard = append(heard, remoteHeard{Heard: h, At: ev.At, keep: a.notificationRetention()})
		}
	}
	if len(heard) == 0 {
		return nil, nil
	}
	return func(w state.Write, n *remoteNode) error {
		for _, h := range heard {
			h.on(w, n)
		}
		return nil
	}, nil
}

type remoteHeard struct {
	Heard remote.Heard
	At    time.Time
	keep  time.Duration
}

func (c remoteHeard) on(w state.Write, n *remoteNode) {
	heard, keep, at := c.Heard, c.keep, c.At
	n.change(w, func(st *remoteState) {
		f := &st.followed
		switch heard.Type {
		case "replay":
			if st.replaced {
				st.notes.WentOn(heard.Replay, keep, at)
			} else {
				st.notes.Replayed(heard.Replay, keep, at)
			}
			st.replaced = false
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
		case "replaced":
			st.replaced = true
		default:
			state := runstatus.RemoteState(heard.Type)
			st.replaced = st.replaced && state == runstatus.RemoteConnected
			if f.State != state {
				f.Since = at
				logf("remote %s: %s %s", f.Name, state, heard.Problem)
			}
			f.State, f.Failure = state, words.Clip(heard.Problem, words.LineCap)
			st.refusedWithoutAgent = heard.RefusedWithoutAgent
			if heard.Hello != nil {
				f.Hello, f.App, f.Version = heard.Hello, otherApp(*heard.Hello), heard.Hello.Version
			}
		}
	})
}
