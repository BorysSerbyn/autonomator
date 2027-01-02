package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const theNotices = "the notices"

type notifyTool struct {
	tending
	unsaved
	sent noticesSent
}

type sentNotices = *archive.Archive[reporters.Notice]

type noticesSent struct {
	looper.Stored[archive.ReadOnly[reporters.Notice], sentNotices]
}

func (*noticesSent) Called() string { return theNotices }

func announced(notices []reporters.Notice) []notifications.Notification {
	out := []notifications.Notification{}
	for _, n := range notices {
		if n.Title != "" {
			out = append(out, n.Notification)
		}
	}
	return out
}

var sentKept = archive.Keep[reporters.Notice]{Within: streams.SeenFor, While: func(n reporters.Notice) bool { return n.Acknowledge || n.DeliveredAt == nil || n.Red }}

func (n *notifyTool) joined(g *graph) {
	n.tending.joined(g)
	sent, err := archive.Open(g.app.Layout.Notices(), sentKept)
	if err != nil {
		logf("the notifications can't all be read: %v", err)
	}
	n.sent.Starts(sent, sent)
	sent.Tells(n.sent.Moved)
}

func (n *notifyTool) Implies() desired.Says { return desired.Says{}.Needing(n.needs()...) }

func (*notifyTool) needs() Dependencies { return permissionsNeeded([]string{notificationsPermission}) }

func (n *notifyTool) notices() archive.ReadOnly[reporters.Notice] { return n.sent.Read() }

func (n *notifyTool) changes(w looper.Write, s reporters.Notice) error {
	return n.sent.Change(w, func(sent sentNotices) error { return sent.Change(s) })
}

func (n *notifyTool) drops(w looper.Write, ids ...string) error {
	return n.sent.Change(w, func(sent sentNotices) error { return sent.Drop(ids...) })
}

func (n *notifyTool) told() reporters.Memory {
	return reporters.Memory{Notices: n.notices().Kept(), Since: time.Now().Add(-sentKept.Within)}
}

func (n *notifyTool) toldRed() []string {
	var keys []string
	for _, s := range n.notices().Kept() {
		if s.Red {
			keys = append(keys, s.About)
		}
	}
	return keys
}

func (n *notifyTool) notRedAnymore(w looper.Write, keys ...string) error {
	var errs []error
	for _, s := range n.notices().Kept() {
		if s.Red && slices.Contains(keys, s.About) {
			s.Red = false
			errs = append(errs, n.changes(w, s))
		}
	}
	return errors.Join(errs...)
}

func (*notifyTool) Name() string       { return NotifyTool }
func (*notifyTool) Key() string        { return notifyToolKey }
func (*notifyTool) called() string     { return "tool" }
func (n *notifyTool) Named() said.Text { return said.T("its tool " + n.Name()) }

func notifyToolJudged(unsaved *string, hooks hooksGo) statustree.Verdict {
	out := notSaved(unsaved, "notifications can't be saved, so they're lost when the daemon stops")
	for i := range out {
		out[i].Quiet = true
	}
	return hooks.shownIn(statustree.Verdict{Problems: out})
}

func (g *graph) notifyTool() *notifyTool { return known(g, &notifyTool{}) }

func (g *graph) waiting() map[string]bool {
	out := map[string]bool{}
	for n := range all[keepsWaitingNotices](g) {
		for _, id := range n.waitingNotices().ids() {
			out[id] = true
		}
	}
	return out
}

type notificationAsked struct{ ID string }

func (q *notificationAsked) answer(_ context.Context, g *graph) (any, error) {
	n, err := g.notifyTool().notices().Get(q.ID)
	return n.Notification, err
}

func (n Notification) apply(w looper.Write, g *graph) error { return n.notified().apply(w, g) }

func (n Notification) notified() *notified {
	n.Notification = notifications.New(n.Notification, time.Now())
	return &notified{n.Notice}
}

type notified struct{ reporters.Notice }

func (c *notified) asker(g *graph) (keepsWaitingNotices, error) {
	if !c.Acknowledge {
		return nil, nil
	}
	for asker := range all[keepsWaitingNotices](g) {
		if asker.Name() == c.Hook {
			return asker, nil
		}
	}
	return nil, fmt.Errorf("%s can't ask for a notification to wait for me", c.Hook)
}

func (n *notifyTool) files(w looper.Write, notices []reporters.Notice) error {
	var errs []error
	for _, notice := range notices {
		_, err := n.file(w, notice)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (n *notifyTool) file(w looper.Write, notice reporters.Notice) (reporters.Notice, error) {
	if err := notifications.Admits(announced(n.notices().Kept()), notice.Notification); err != nil {
		return notice, err
	}
	filed := notice
	err := n.sent.Change(w, func(sent sentNotices) (err error) { filed, err = sent.Append(notice); return err })
	if notice.About != "" && !notice.Red {
		err = errors.Join(err, n.notRedAnymore(w, notice.About))
	}
	n.saved(w, "a notification", err)
	return filed, nil
}

func (c *notified) apply(w looper.Write, g *graph) error {
	tool := g.notifyTool()
	asker, err := c.asker(g)
	if err != nil {
		return err
	}
	if asker != nil {
		if err := notifications.Full(asker.Name(), len(asker.waitingNotices().ids())); err != nil {
			return err
		}
	}
	filed, err := tool.file(w, c.Notice)
	if err != nil {
		return err
	}
	c.Notification = filed.Notification
	if asker != nil {
		asker.waitingNotices().add(w, filed.ID)
	}
	return nil
}

func (g *graph) acknowledge(ctx context.Context, ids []string, all bool) ([]notifications.Notification, error) {
	sent := g.notifyTool().notices()
	var unknown []error
	for _, id := range ids {
		if _, err := sent.Get(id); err != nil {
			unknown = append(unknown, err)
		}
	}
	if len(unknown) > 0 {
		return nil, errors.Join(unknown...)
	}
	c := &acknowledged{IDs: ids, All: all}
	_, err := g.heeds(ctx, c)
	return append([]notifications.Notification{}, slices.Concat(c.done...)...), err
}

type acknowledged struct {
	IDs  []string
	All  bool
	done [][]notifications.Notification
}

func (c *acknowledged) asks(g *graph) (each askedChanges, err error) {
	for n := range all[keepsWaitingNotices](g) {
		if len(n.waitingNotices().ids()) > 0 {
			each = append(each, askedOf(n, c.by(len(each)))...)
		}
	}
	c.done = make([][]notifications.Notification, len(each))
	return each, nil
}

func (c *acknowledged) by(at int) looper.Change[keepsWaitingNotices] {
	return func(w looper.Write, n keepsWaitingNotices) error {
		var errs []error
		for _, id := range n.waitingNotices().acknowledge(w, c.IDs, c.All) {
			n, err := n.tendedBy().g.notifyTool().notices().Get(id)
			errs = append(errs, err)
			if err == nil {
				c.done[at] = append(c.done[at], n.Notification)
			}
		}
		return errors.Join(errs...)
	}
}

type delivered struct {
	Remote string
	IDs    []string
	At     *time.Time
	Marked []string
}

func (c *delivered) asks(g *graph) (askedChanges, error) {
	if c.Remote == "" {
		return askedOf(g.notifyTool(), c.byMe), nil
	}
	n := g.remoteNode(c.Remote)
	if n == nil {
		return nil, nil
	}
	return askedOf(n, func(w looper.Write, n *remoteNode) error {
		n.change(w, func(st *remoteState) { c.Marked = st.notes.MarkDelivered(c.IDs, c.At) })
		return nil
	}), nil
}

func (c *delivered) byMe(w looper.Write, tool *notifyTool) error {
	var errs []error
	for _, n := range tool.notices().Kept() {
		if n.Delivers(c.At) && slices.Contains(c.IDs, n.ID) {
			n.DeliveredAt = c.At
			c.Marked = append(c.Marked, n.ID)
			errs = append(errs, tool.changes(w, n))
		}
	}
	return errors.Join(errs...)
}

func (g *graph) agedNotices(retention time.Duration, now time.Time) ([]string, error) {
	stands := g.waiting()
	for _, n := range g.notifyTool().notices().Kept() {
		if n.Red && g.has(n.About) {
			stands[n.ID] = true
		}
	}
	listed, err := g.notifyTool().notices().Listed()
	var old []string
	for _, f := range listed {
		if now.Sub(f.At) > retention && !stands[f.ID] {
			old = append(old, f.ID)
		}
	}
	return old, err
}

func (a *App) notificationRetention() time.Duration {
	return time.Duration(a.Settings().Int("notifications.retention-days")) * 24 * time.Hour
}
