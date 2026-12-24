package engine

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type remotesSection struct{}

func (remotesSection) take(g *graph, c *configRead) (did []statustree.Node) {
	for name := range c.remotes {
		keep(g, newRemoteNode(name))
	}
	for _, n := range allKept[*remoteNode](g) {
		if was, is := n.definition.Load(), c.remotes[n.name]; !same(was, is) {
			n.definition.Store(is)
			n.change(func(st *remoteState) { *st = *n.unheard() })
			did = append(did, n)
		}
	}
	return did
}

func (n *remoteNode) following() string { return "follow " + n.name }

func (n *remoteNode) follow() (lines streams.Lines, key string, needed bool) {
	def, otherApps := n.def(), n.g.app.Settings().Bool(OtherAppsSetting)
	return func(ctx context.Context, _ string, w io.Writer) error {
		return remote.Follow(ctx, w, RemoteTransport(def, true), otherApps)
	}, strings.Join([]string{def.Destination, def.Command, strconv.FormatBool(otherApps)}, "\x00"), true
}

func (n *remoteNode) hear(_ context.Context, a *App, d dispatch.Due) (ownChange[*remoteNode], error) {
	var heard []remoteHeard
	for _, ev := range d.Occurrence.Observed() {
		var h remote.Heard
		if raw, err := json.Marshal(ev.Data); err == nil && json.Unmarshal(raw, &h) == nil {
			heard = append(heard, remoteHeard{Heard: h, At: ev.At, keep: a.notificationRetention()})
		}
	}
	if len(heard) == 0 {
		return nil, nil
	}
	return func(n *remoteNode) (bool, error) {
		for _, h := range heard {
			h.on(n)
		}
		return true, nil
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
			st.refusedWithoutAgent = heard.RefusedWithoutAgent
			if heard.Hello != nil {
				f.Hello, f.App, f.Version = heard.Hello, otherApp(*heard.Hello), heard.Hello.Version
			}
		}
	})
}
