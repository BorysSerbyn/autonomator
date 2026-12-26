package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const failureNotificationsSetting = "runs.failure-notifications"

type notifyTool struct {
	ownHooks
	met
	unsaved
	sent atomic.Pointer[archive.Archive[reporters.Notice]]
}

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
	n.ownHooks.joined(g)
	sent, err := archive.Open(g.app.Layout.Notices(), sentKept)
	if err != nil {
		logf("the notifications can't all be read: %v", err)
	}
	n.sent.Store(sent)
}

func (*notifyTool) needs() Dependencies { return permissionsNeeded([]string{notificationsPermission}) }

func (n *notifyTool) Implies() []statustree.Node { return n.needs().nodes() }

func (n *notifyTool) edges() []edge { return n.g.lookup(n.needs()) }

func (n *notifyTool) notices() *archive.Archive[reporters.Notice] { return n.sent.Load() }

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

func (n *notifyTool) notRedAnymore(keys ...string) error {
	var errs []error
	for _, s := range n.notices().Kept() {
		if s.Red && slices.Contains(keys, s.About) {
			s.Red = false
			errs = append(errs, n.notices().Change(s))
		}
	}
	return errors.Join(errs...)
}

func (n *notifyTool) belowTheApp() bool { return n.g.app.failureNotifications() }

func (*notifyTool) Name() string                    { return NotifyTool }
func (*notifyTool) Key() string                     { return toolKey + NotifyTool }
func (n *notifyTool) Below() []statustree.Node      { return below(n.edges()) }
func (*notifyTool) called() string                  { return "tool" }
func (*notifyTool) outcome() runstatus.Outcome      { return "" }
func (*notifyTool) describe(*App, *DependencyFacts) {}
func (n *notifyTool) Named() said.Text              { return said.T("its tool " + n.Name()) }

const toolKey = "tool:"

func (n *notifyTool) Verdict() statustree.Verdict {
	out := n.problems("notifications can't be saved, so they're lost when the daemon stops")
	for i := range out {
		out[i].Quiet = true
	}
	return statustree.Verdict{Problems: out}
}

func (g *graph) notifyTool() *notifyTool { return known(g, &notifyTool{}) }

func (a *App) failureNotifications() bool {
	return a.Settings().Bool(failureNotificationsSetting)
}

func (g *graph) waiting() map[string]bool {
	out := map[string]bool{}
	for _, n := range all[keepsWaitingNotices](g) {
		for _, id := range n.waitingNotices().ids() {
			out[id] = true
		}
	}
	return out
}

func (g *graph) standing(ns []notifications.Notification) *notifications.File {
	waiting := g.waiting()
	f := &notifications.File{Notifications: make([]notifications.Standing, len(ns))}
	for i, n := range ns {
		f.Notifications[i] = notifications.Standing{Notification: n, Waiting: waiting[n.ID]}
	}
	return f
}

type notesAsked struct {
	Remote, ID string
	All        bool
}

func (q *notesAsked) answer(_ context.Context, g *graph) (any, error) {
	sent := g.notifyTool().notices()
	switch {
	case q.Remote != "":
		if n := g.remoteNode(q.Remote); n != nil {
			return n.notes(), nil
		}
		return nil, fmt.Errorf("no remote %q", q.Remote)
	case q.ID != "":
		n, err := sent.Get(q.ID)
		return g.standing([]notifications.Notification{n.Notification}), err
	case q.All:
		all, err := sent.From(time.Time{})
		return g.standing(announced(all)), err
	}
	return g.standing(announced(sent.Kept())), nil
}

func (c *Client) notesOf(remote string, all bool) (*notifications.File, error) {
	return answered[*notifications.File](c, &notesAsked{Remote: remote, All: all})
}

func (c *Client) Notifications() (*notifications.File, error) { return c.notesOf("", false) }

func (c *Client) notification(id string) (notifications.Standing, error) {
	f, err := answered[*notifications.File](c, &notesAsked{ID: id})
	if err != nil {
		return notifications.Standing{}, err
	}
	return f.Notifications[0], nil
}

func (n Notification) apply(g *graph) (effect, error) {
	if n.Log {
		logf("%s", n.Title)
		return effect{}, nil
	}
	return n.notified().apply(g)
}

func (n Notification) notified() *notified {
	n.Notification = notifications.New(n.Notification, time.Now())
	return &notified{n.Notice}
}

type notified struct{ reporters.Notice }

func (c *notified) asker(g *graph) (keepsWaitingNotices, error) {
	if !c.Acknowledge {
		return nil, nil
	}
	for _, asker := range all[keepsWaitingNotices](g) {
		if asker.Name() == c.Hook {
			return asker, nil
		}
	}
	return nil, fmt.Errorf("%s can't ask for a notification to wait for me", c.Hook)
}

func (n *notifyTool) file(notice reporters.Notice) (reporters.Notice, error) {
	if err := notifications.Admits(announced(n.notices().Kept()), notice.Notification); err != nil {
		return notice, err
	}
	filed, err := n.notices().Append(notice)
	if notice.About != "" && !notice.Red {
		err = errors.Join(err, n.notRedAnymore(notice.About))
	}
	n.saved("a notification", err)
	return filed, nil
}

func (c *notified) apply(g *graph) (effect, error) {
	tool := g.notifyTool()
	asker, err := c.asker(g)
	if err != nil {
		return effect{}, err
	}
	if asker != nil {
		if err := notifications.Full(asker.Name(), len(asker.waitingNotices().ids())); err != nil {
			return effect{}, err
		}
	}
	filed, err := tool.file(c.Notice)
	if err != nil {
		return effect{}, err
	}
	c.Notification = filed.Notification
	nodes := []statustree.Node{tool}
	if asker != nil {
		asker.waitingNotices().add(filed.ID)
		nodes = append(nodes, asker)
	}
	return changed(nodes...), nil
}

func (g *graph) acknowledge(ids []string, all bool) ([]notifications.Notification, error) {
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
	err := g.loop.apply(c)
	return c.done, err
}

type acknowledged struct {
	IDs  []string
	All  bool
	done []notifications.Notification
}

func (c *acknowledged) apply(g *graph) (effect, error) {
	sent := g.notifyTool().notices()
	c.done = []notifications.Notification{}
	var errs []error
	var askers []statustree.Node
	for _, n := range all[keepsWaitingNotices](g) {
		done := n.waitingNotices().acknowledge(c.IDs, c.All)
		if len(done) == 0 {
			continue
		}
		askers = append(askers, n)
		for _, id := range done {
			n, err := sent.Get(id)
			errs = append(errs, err)
			if err == nil {
				c.done = append(c.done, n.Notification)
			}
		}
	}
	return changed(askers...), errors.Join(errs...)
}

type delivered struct {
	Remote string
	IDs    []string
	At     time.Time
}

func (c *delivered) apply(g *graph) (effect, error) {
	if c.Remote != "" {
		n := g.remoteNode(c.Remote)
		if n == nil {
			return effect{}, nil
		}
		n.change(func(st *remoteState) { st.notes.MarkDelivered(c.IDs, c.At) })
		return changed(n), nil
	}
	sent := g.notifyTool().notices()
	var errs []error
	for _, n := range sent.Kept() {
		if n.DeliveredAt == nil && slices.Contains(c.IDs, n.ID) {
			n.DeliveredAt = &c.At
			errs = append(errs, sent.Change(n))
		}
	}
	return changed(), errors.Join(errs...)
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
