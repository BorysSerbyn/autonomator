package engine

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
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
		var is *config.RemoteCore
		if def, ok := c.remotes[n.name]; ok {
			is = &def
		}
		if was := n.definition.Load(); !reflect.DeepEqual(was, is) {
			n.definition.Store(is)
			n.change(func(st *remoteState) { *st = *n.unheard() })
			did = append(did, n)
		}
	}
	return did
}

func (n *remoteNode) follow() streams.Run {
	def, otherApps := n.def(), n.g.app.Settings().Bool(OtherAppsSetting)
	r := ownStream("follow "+n.name, func(ctx context.Context, _ string, w io.Writer) error {
		return remote.Follow(ctx, w, RemoteTransport(def, true), otherApps)
	})
	r.Key = strings.Join([]string{def.Destination, def.Command, strconv.FormatBool(otherApps)}, "\x00")
	return r
}

func (g *graph) holdRemotes() {
	for _, n := range allKept[*remoteNode](g) {
		if !n.present() {
			continue
		}
		g.hold(g.sensor(reachingPrefix+n.name, onStream(n.follow().Stream.Name), func(_ context.Context, _ *App, d dispatch.Due) ([]Mutation, error) {
			var heard []Mutation
			for _, ev := range d.Occurrence.Observed() {
				var h remote.Heard
				if raw, err := json.Marshal(ev.Data); err == nil && json.Unmarshal(raw, &h) == nil {
					heard = append(heard, &remoteHeard{Name: n.name, Heard: h, At: ev.At})
				}
			}
			return heard, nil
		}))
	}
}

const reachingPrefix = "reach "

type remoteHeard struct {
	Name  string
	Heard remote.Heard
	At    time.Time
}

func (c *remoteHeard) apply(g *graph) (effect, error) {
	n := g.remoteNode(c.Name)
	if n == nil {
		return effect{}, nil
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
			st.refusedWithoutAgent = heard.RefusedWithoutAgent
			if heard.Hello != nil {
				f.Hello, f.App, f.Version = heard.Hello, otherApp(*heard.Hello), heard.Hello.Version
			}
		}
	})
	return changed(n), nil
}
