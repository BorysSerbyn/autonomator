package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const failureNotificationsSetting = "runs.failure-notifications"

type notifyTool struct {
	met
	links
	sent    atomic.Pointer[archive.Archive[sentNotice]]
	unfiled atomic.Pointer[string]
}

type sentNotice struct {
	notifications.Notification
	About    string `json:"about,omitempty"`
	StillRed bool   `json:"stillRed,omitempty"`
}

func (n sentNotice) FiledAs(id string) sentNotice {
	n.Notification = n.Notification.FiledAs(id)
	return n
}

func bare(sent []sentNotice) []notifications.Notification {
	out := make([]notifications.Notification, len(sent))
	for i, n := range sent {
		out[i] = n.Notification
	}
	return out
}

var sentKept = archive.Keep[sentNotice]{Within: streams.SeenFor, While: func(n sentNotice) bool { return n.Acknowledge || n.DeliveredAt == nil || n.StillRed }}

func (n *notifyTool) define(g *graph) {
	if n.sent.Load() == nil {
		sent, err := archive.Open(g.app.Layout.Notices(), sentKept)
		if err != nil {
			logf("the notifications can't all be read: %v", err)
		}
		n.sent.CompareAndSwap(nil, sent)
	}
	n.link([]edge{{to: g.permission(notificationsPermission)}})
}

func (n *notifyTool) notices() *archive.Archive[sentNotice] {
	if sent := n.sent.Load(); sent != nil {
		return sent
	}
	return archive.InMemory(sentKept)
}

func (n *notifyTool) toldRed() []string {
	var keys []string
	for _, s := range n.notices().Kept() {
		if s.StillRed {
			keys = append(keys, s.About)
		}
	}
	return keys
}

func (n *notifyTool) notRedAnymore(keys ...string) error {
	var errs []error
	for _, s := range n.notices().Kept() {
		if s.StillRed && slices.Contains(keys, s.About) {
			s.StillRed = false
			errs = append(errs, n.notices().Change(s))
		}
	}
	return errors.Join(errs...)
}

func (n *notifyTool) dropped(keys []string) {
	if err := n.notRedAnymore(keys...); err != nil {
		logf("what was last told of what's gone can't be saved: %v", err)
	}
}

func (*notifyTool) Name() string                    { return NotifyTool }
func (*notifyTool) Key() string                     { return toolKey + NotifyTool }
func (n *notifyTool) Below() []statustree.Node      { return n.links.Below() }
func (*notifyTool) Notifies() bool                  { return false }
func (*notifyTool) called() string                  { return "tool" }
func (*notifyTool) outcome() runstatus.Outcome      { return "" }
func (*notifyTool) describe(*App, *DependencyFacts) {}
func (n *notifyTool) Named() said.Text              { return said.T("its tool " + n.Name()) }

const toolKey = "tool:"

func (n *notifyTool) Verdict() statustree.Verdict {
	if why := n.unfiled.Load(); why != nil {
		return statustree.Verdict{Problems: []problem.Problem{{What: said.T("notifications can't be saved, so they're lost when the daemon stops: " + *why), Severity: problem.Error}}}
	}
	return statustree.Verdict{}
}

func (n *notifyTool) filed(err error) {
	if err == nil {
		n.unfiled.Store(nil)
		return
	}
	logf("a notification can't be saved: %v", err)
	n.unfiled.Store(new(innermost(err)))
}

func (g *graph) notifyTool() *notifyTool { return keep(g, &notifyTool{}) }

func (a *App) failureNotifications() bool {
	return a.Settings().Bool(failureNotificationsSetting)
}

func (g *graph) waiting() map[string]bool {
	out := map[string]bool{}
	for _, n := range allKept[keepsWaitingNotices](g) {
		for _, id := range n.waitingNotices().ids() {
			out[id] = true
		}
	}
	return out
}

func (g *graph) standing(ns ...sentNotice) *notifications.File {
	waiting := g.waiting()
	f := &notifications.File{Notifications: make([]notifications.Standing, len(ns))}
	for i, n := range ns {
		f.Notifications[i] = notifications.Standing{Notification: n.Notification, Waiting: waiting[n.ID]}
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
		return g.standing(n), err
	case q.All:
		all, err := sent.From(time.Time{})
		return g.standing(all...), err
	}
	return g.standing(sent.Kept()...), nil
}

func (a *App) notesOf(remote string, all bool) (*notifications.File, error) {
	return answered[*notifications.File](a, &notesAsked{Remote: remote, All: all})
}

func (a *App) Notifications() (*notifications.File, error) { return a.notesOf("", false) }

func (a *App) notification(id string) (notifications.Standing, error) {
	f, err := answered[*notifications.File](a, &notesAsked{ID: id})
	if err != nil {
		return notifications.Standing{}, err
	}
	return f.Notifications[0], nil
}

func (n Notification) apply(g *graph) (effect, error) { return n.notified().apply(g) }

func (n Notification) notified() *notified {
	return &notified{Notification: notifications.New(n.Notification, time.Now()), About: n.About, Red: n.Red}
}

type notified struct {
	Notification notifications.Notification
	About        string
	Red          bool
}

func (c *notified) asker(g *graph) (keepsWaitingNotices, error) {
	if !c.Notification.Acknowledge {
		return nil, nil
	}
	for _, asker := range allKept[keepsWaitingNotices](g) {
		if asker.Name() == c.Notification.Hook {
			return asker, nil
		}
	}
	return nil, fmt.Errorf("%s can't ask for a notification to wait for me", c.Notification.Hook)
}

func (c *notified) apply(g *graph) (effect, error) {
	tool := g.notifyTool()
	if err := notifications.Admits(bare(tool.notices().Kept()), c.Notification); err != nil {
		return effect{}, err
	}
	asker, err := c.asker(g)
	if err != nil {
		return effect{}, err
	}
	if asker != nil {
		if err := notifications.Full(asker.Name(), len(asker.waitingNotices().ids())); err != nil {
			return effect{}, err
		}
	}
	filed, err := tool.notices().Append(sentNotice{c.Notification, c.About, c.Red})
	c.Notification = filed.Notification
	if c.About != "" && !c.Red {
		err = errors.Join(err, tool.notRedAnymore(c.About))
	}
	tool.filed(err)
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
	for _, n := range allKept[keepsWaitingNotices](g) {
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
		if n.StillRed && g.has(n.About) {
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

type notificationsDropped struct{ IDs []string }

func (c *notificationsDropped) apply(g *graph) (effect, error) {
	return changed(), g.notifyTool().notices().Drop(c.IDs...)
}

func (a *App) notificationRetention() time.Duration {
	return time.Duration(a.Settings().Int("notifications.retention-days")) * 24 * time.Hour
}
