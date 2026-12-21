package engine

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const failureNotificationsSetting = "runs.failure-notifications"

type inbox struct {
	kindless
	links
	told    atomic.Pointer[archive.Archive[notifications.Notification]]
	open    atomic.Pointer[[]string]
	unfiled atomic.Pointer[string]
}

type inboxSaved struct {
	Open []string `json:"open,omitempty"`
}

var toldKept = archive.Keep[notifications.Notification]{Within: streams.SeenFor, While: func(n notifications.Notification) bool { return n.Waiting() || n.Pending() }}

func (n *inbox) define(g *graph) {
	if n.told.Load() != nil {
		return
	}
	told, err := archive.Open(g.app.Layout.Inbox(), toldKept)
	if err != nil {
		logf("the notifications can't all be read: %v", err)
	}
	n.told.CompareAndSwap(nil, told)
}

func (n *inbox) notices() *archive.Archive[notifications.Notification] {
	if told := n.told.Load(); told != nil {
		return told
	}
	return archive.InMemory(toldKept)
}

func (n *inbox) kept() *notifications.File {
	return &notifications.File{Notifications: n.notices().Kept()}
}

func (n *inbox) forgotten(hook string) error {
	var gone []string
	for _, note := range n.kept().Waiting() {
		if note.Hook == hook {
			gone = append(gone, note.ID)
		}
	}
	return n.notices().Drop(gone...)
}

func (n *inbox) dropped(keys []string) {
	for {
		was := n.open.Load()
		if was == nil {
			return
		}
		open := slices.DeleteFunc(slices.Clone(*was), func(k string) bool { return slices.Contains(keys, k) })
		if len(open) == len(*was) || n.open.CompareAndSwap(was, &open) {
			return
		}
	}
}

func (n *inbox) opened() []string {
	if o := n.open.Load(); o != nil {
		return *o
	}
	return nil
}

func (*inbox) Name() string               { return "inbox" }
func (n *inbox) Below() []statustree.Node { return n.links.Below() }

func (n *inbox) Problems() []problem.Problem {
	out := waitingProblems(n.kept().Waiting())
	if why := n.unfiled.Load(); why != nil {
		out = append(out, problem.Problem{What: said.T("notifications can't be saved, so they're lost when the daemon stops: " + *why), Severity: problem.Error})
	}
	return out
}

func (n *inbox) filed(err error) {
	if err == nil {
		n.unfiled.Store(nil)
		return
	}
	logf("a notification can't be saved: %v", err)
	n.unfiled.Store(new(innermost(err)))
}

func (n *inbox) Shows(*statustree.Tree) runstatus.Status {
	return runstatus.Status{PendingAcknowledgements: len(n.kept().Waiting())}
}

func (g *graph) inbox() *inbox { return keep(g, &inbox{}) }

func (g *graph) holdInbox() {
	n := g.hold(&inbox{}).(*inbox)
	var below []edge
	if g.app.failureNotifications() {
		below = append(below, edge{to: g.permission(notificationsPermission)})
	}
	n.link(below)
}

func (a *App) failureNotifications() bool {
	return a.Settings().Bool(failureNotificationsSetting)
}

func (n *inbox) saved() any {
	if open := n.opened(); len(open) > 0 {
		return inboxSaved{Open: open}
	}
	return nil
}

func (n *inbox) restore(s atomicfile.States, key string) error {
	saved, err := atomicfile.Load[inboxSaved](s, key)
	n.open.Store(&saved.Open)
	return err
}

func waitingProblems(waiting []notifications.Notification) []problem.Problem {
	if len(waiting) == 0 {
		return nil
	}
	what := "1 notification waits for me to acknowledge it"
	if len(waiting) > 1 {
		what = strconv.Itoa(len(waiting)) + " notifications wait for me to acknowledge them"
	}
	return []problem.Problem{{What: said.T(what), Fix: said.T(said.Cmd("notifications", "list", "--waiting")),
		Severity: problem.Attention, Opens: runstatus.Target{Action: "show-notifications"}}}
}

type notesAsked struct {
	Remote, ID string
	All        bool
}

func (q *notesAsked) answer(_ context.Context, g *graph) (any, error) {
	switch {
	case q.Remote != "":
		if n := g.remoteNode(q.Remote); n != nil {
			return n.notes(), nil
		}
		return &notifications.File{}, nil
	case q.ID != "":
		n, err := g.inbox().notices().Get(q.ID)
		return &notifications.File{Notifications: []notifications.Notification{n}}, err
	case q.All:
		all, err := g.inbox().notices().From(time.Time{})
		return &notifications.File{Notifications: all}, err
	}
	return g.inbox().kept(), nil
}

func (a *App) notesOf(remote string, all bool) (*notifications.File, error) {
	return answered[*notifications.File](a, &notesAsked{Remote: remote, All: all})
}

func (a *App) Notifications() (*notifications.File, error) { return a.notesOf("", false) }

func (a *App) notification(id string) (notifications.Notification, error) {
	f, err := answered[*notifications.File](a, &notesAsked{ID: id})
	if err != nil {
		return notifications.Notification{}, err
	}
	return f.Notifications[0], nil
}

func (a *App) notify(n notifications.Notification, now time.Time) (notifications.Notification, error) {
	c := &notified{Notification: notifications.New(n, now)}
	err := a.change(c)
	return c.Notification, err
}

func (n Notification) apply(g *graph) error { return n.notified().apply(g) }

func (n Notification) notified() *notified {
	return &notified{Notification: notifications.New(n.Notification, time.Now()), Problem: n.Problem, Recovered: n.Recovered}
}

func (n Notification) unchanged(g *graph) bool { return n.notified().dropped(g) }

func (Notification) changed(g *graph) []statustree.Node { return []statustree.Node{g.inbox()} }

type notified struct {
	Notification       notifications.Notification
	Problem, Recovered string
}

func (c *notified) dropped(g *graph) bool {
	open := g.inbox().opened()
	switch {
	case c.Problem != "":
		return slices.Contains(open, c.Problem) || !g.app.failureNotifications()
	case c.Recovered != "":
		return !slices.Contains(open, c.Recovered)
	}
	return false
}

func (*notified) changed(g *graph) []statustree.Node { return []statustree.Node{g.inbox()} }

func (c *notified) apply(g *graph) error {
	in := g.inbox()
	open := in.opened()
	switch {
	case c.dropped(g):
		return nil
	case c.Problem != "":
		in.open.Store(new(append(slices.Clone(open), c.Problem)))
	case c.Recovered != "":
		in.open.Store(new(slices.DeleteFunc(slices.Clone(open), func(k string) bool { return k == c.Recovered })))
	}
	if err := in.kept().Admits(c.Notification); err != nil {
		return err
	}
	filed, err := in.notices().Append(c.Notification)
	c.Notification = filed
	in.filed(err)
	return nil
}

func (g *graph) acknowledge(ids []string, all bool, at time.Time) ([]notifications.Notification, error) {
	told := g.inbox().notices()
	var unknown []error
	for _, id := range ids {
		if _, err := told.Get(id); err != nil {
			unknown = append(unknown, err)
		}
	}
	if len(unknown) > 0 {
		return nil, errors.Join(unknown...)
	}
	c := &acknowledged{IDs: ids, All: all, At: at}
	err := g.loop.apply(c)
	return c.done, err
}

type acknowledged struct {
	IDs  []string
	All  bool
	At   time.Time
	done []notifications.Notification
}

func (c *acknowledged) apply(g *graph) error {
	told := g.inbox().notices()
	c.done = []notifications.Notification{}
	var errs []error
	for _, n := range told.Kept() {
		if n.Waiting() && (c.All || slices.Contains(c.IDs, n.ID)) {
			n.AcknowledgedAt = &c.At
			c.done = append(c.done, n)
			errs = append(errs, told.Change(n))
		}
	}
	return errors.Join(errs...)
}

type delivered struct {
	Remote string
	IDs    []string
	At     time.Time
}

func (c *delivered) changed(g *graph) []statustree.Node {
	if n := g.remoteNode(c.Remote); c.Remote != "" && n != nil {
		return []statustree.Node{n}
	}
	return nil
}

func (c *delivered) apply(g *graph) error {
	if c.Remote != "" {
		if n := g.remoteNode(c.Remote); n != nil {
			n.change(func(st *remoteState) { st.notes.MarkDelivered(c.IDs, c.At) })
		}
		return nil
	}
	told := g.inbox().notices()
	var errs []error
	for _, n := range told.Kept() {
		if n.DeliveredAt == nil && slices.Contains(c.IDs, n.ID) {
			n.DeliveredAt = &c.At
			errs = append(errs, told.Change(n))
		}
	}
	return errors.Join(errs...)
}

func (n *inbox) aged(retention time.Duration, now time.Time) ([]string, error) {
	told := n.notices()
	waiting := map[string]bool{}
	for _, note := range told.Kept() {
		waiting[note.ID] = note.Waiting()
	}
	listed, err := told.Listed()
	var old []string
	for _, f := range listed {
		if now.Sub(f.At) > retention && !waiting[f.ID] {
			old = append(old, f.ID)
		}
	}
	return old, err
}

type notificationsDropped struct{ IDs []string }

func (c *notificationsDropped) apply(g *graph) error { return g.inbox().notices().Drop(c.IDs...) }

func (a *App) notificationRetention() time.Duration {
	return time.Duration(a.Settings().Int("notifications.retention-days")) * 24 * time.Hour
}

func (n *inbox) Key() string { return n.Name() }
