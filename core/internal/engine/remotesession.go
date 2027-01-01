package engine

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (n *remoteNode) following() string { return "follow " + n.name }

func (n *remoteNode) follow(def *remoteDefinition, set settings.Values) whatItReads {
	if def == nil {
		return whatItReads{}
	}
	at, otherApps := def.Address, set.Bool(OtherAppsSetting)
	return whatItReads{func(ctx context.Context, _ string, w io.Writer) error {
		return remote.Follow(ctx, w, RemoteTransport(at, true), otherApps)
	}, strings.Join([]string{at.Destination, at.Command, strconv.FormatBool(otherApps)}, "\x00"), true}
}

func (n *remoteNode) hear(_ context.Context, a *App, by sequencer.Fired) (ownChange[*remoteNode], error) {
	var heard []remoteHeard
	for _, ev := range by.Observed {
		var h remote.Heard
		if raw, err := json.Marshal(ev.Data); err == nil && json.Unmarshal(raw, &h) == nil {
			heard = append(heard, remoteHeard{Heard: h, At: ev.At, keep: a.notificationRetention()})
		}
	}
	if len(heard) == 0 {
		return nil, nil
	}
	return func(n *remoteNode) error {
		for _, h := range heard {
			h.on(n)
		}
		return nil
	}, nil
}

type remoteHeard struct {
	Heard remote.Heard
	At    time.Time
	keep  time.Duration
}

func (c remoteHeard) on(n *remoteNode) {
	heard, keep, at := c.Heard, c.keep, c.At
	n.change(func(st *remoteState) {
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
