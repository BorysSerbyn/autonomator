package engine

import (
	"context"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const failureNotificationsSetting = "runs.failure-notifications"

type inbox struct {
	kindless
	links
	told notes
	open atomic.Pointer[[]string]
}

type inboxSaved struct {
	notifications.File
	Open []string `json:"open,omitempty"`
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

func (*inbox) Name() string                  { return "inbox" }
func (n *inbox) Below() []statustree.Node    { return n.links.Below() }
func (n *inbox) Problems() []problem.Problem { return waitingProblems(n.told.read().Waiting()) }

func (n *inbox) Shows(*statustree.Tree) runstatus.Status {
	return runstatus.Status{PendingAcknowledgements: len(n.told.read().Waiting())}
}

func (g *graph) inbox() *inbox {
	n, _ := known(g, &inbox{})
	return n
}

func (g *graph) holdInbox() {
	n := g.hold(&inbox{}).(*inbox)
	var below []edge
	if g.app.failureNotifications() {
		below = append(below, edge{to: g.permission("notifications")})
	}
	n.link(below)
}

func (a *App) failureNotifications() bool {
	vals, err := a.Settings()
	return err == nil && vals.Bool(failureNotificationsSetting)
}

func (n *inbox) saved() any {
	if f, open := n.told.read(), n.opened(); len(f.Notifications) > 0 || len(open) > 0 {
		return inboxSaved{File: *f, Open: open}
	}
	return nil
}

func (n *inbox) restore(s atomicfile.States, key string) error {
	saved, err := atomicfile.Load[inboxSaved](s, key)
	n.told.p.Store(&saved.File)
	n.open.Store(&saved.Open)
	return err
}

type notes struct {
	p atomic.Pointer[notifications.File]
}

func (n *notes) read() *notifications.File {
	if f := n.p.Load(); f != nil {
		return f
	}
	return &notifications.File{}
}

func (n *notes) change(change func(f *notifications.File) error) error {
	f := &notifications.File{Notifications: slices.Clone(n.read().Notifications)}
	if err := change(f); err != nil {
		return err
	}
	n.p.Store(f)
	return nil
}

func (n *notes) has(ids []string, all bool) bool {
	return slices.ContainsFunc(n.read().Notifications, func(m notifications.Notification) bool { return all || slices.Contains(ids, m.ID) })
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

type waiter interface {
	statustree.Node
	waitingNotes() *notes
}

func (g *graph) allNotes() []*notes {
	out := []*notes{&g.inbox().told}
	for _, x := range installed[waiter](g) {
		out = append(out, x.waitingNotes())
	}
	return out
}

func (g *graph) keeping(n notifications.Notification) *notes {
	for _, x := range installed[waiter](g) {
		if x.Name() == n.Hook && n.Waiting() {
			return x.waitingNotes()
		}
	}
	return &g.inbox().told
}

func (g *graph) toldNotes() *notifications.File {
	var all []notifications.Notification
	for _, n := range g.allNotes() {
		all = append(all, n.read().Notifications...)
	}
	slices.SortStableFunc(all, func(a, b notifications.Notification) int { return a.At.Compare(b.At) })
	return &notifications.File{Notifications: all}
}

type notesAsked struct{ Remote string }

func (q *notesAsked) answer(_ context.Context, g *graph) (any, error) {
	if q.Remote != "" {
		if n := g.remoteNode(q.Remote); n != nil {
			return n.notes(), nil
		}
		return &notifications.File{}, nil
	}
	return g.toldNotes(), nil
}

func (a *App) notesOf(remote string) (*notifications.File, error) {
	return answered[*notifications.File](a, &notesAsked{Remote: remote})
}

func (a *App) Notifications() (*notifications.File, error) { return a.notesOf("") }

func (a *App) Notify(n notifications.Notification, at time.Time) (notifications.Notification, error) {
	return a.notify(n, at)
}

func (a *App) notify(n notifications.Notification, now time.Time) (notifications.Notification, error) {
	n = notifications.New(n, now)
	return n, a.change(&notified{Notification: n})
}

func (n Notification) apply(g *graph) error {
	return (&notified{Notification: notifications.New(n.Notification, time.Now()), Problem: n.Problem, Recovered: n.Recovered}).apply(g)
}

type notified struct {
	Notification       notifications.Notification
	Problem, Recovered string
}

func (c *notified) apply(g *graph) error {
	in := g.inbox()
	open := in.opened()
	switch {
	case c.Problem != "" && (slices.Contains(open, c.Problem) || !g.app.failureNotifications()):
		return nil
	case c.Problem != "":
		in.open.Store(new(append(slices.Clone(open), c.Problem)))
	case c.Recovered != "" && !slices.Contains(open, c.Recovered):
		return nil
	case c.Recovered != "":
		in.open.Store(new(slices.DeleteFunc(slices.Clone(open), func(k string) bool { return k == c.Recovered })))
	}
	keep := g.app.notificationKeep()
	if err := g.toldNotes().Add(c.Notification, keep); err != nil {
		return err
	}
	g.keepTold(notifications.File{Notifications: []notifications.Notification{c.Notification}})
	return g.inbox().told.change(func(f *notifications.File) error {
		f.Prune(keep, c.Notification.At)
		return nil
	})
}

func (g *graph) acknowledge(ids []string, all bool, at time.Time) ([]notifications.Notification, error) {
	if _, err := g.toldNotes().Acknowledge(ids, all, at); err != nil {
		return nil, err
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
	done := []notifications.Notification{}
	for _, x := range installed[waiter](g) {
		if w := x.waitingNotes(); w.has(c.IDs, c.All) {
			_ = w.change(func(f *notifications.File) error {
				done = append(done, acknowledgedIn(f, c.IDs, c.All, c.At)...)
				f.Notifications = slices.DeleteFunc(f.Notifications, func(n notifications.Notification) bool { return !n.Waiting() })
				return nil
			})
		}
	}
	keep := g.app.notificationKeep()
	return g.inbox().told.change(func(f *notifications.File) error {
		c.done = append(acknowledgedIn(f, c.IDs, c.All, c.At), done...)
		f.Notifications = append(f.Notifications, done...)
		slices.SortStableFunc(f.Notifications, func(a, b notifications.Notification) int { return a.At.Compare(b.At) })
		f.Prune(keep, c.At)
		return nil
	})
}

func acknowledgedIn(f *notifications.File, ids []string, all bool, at time.Time) []notifications.Notification {
	var here []string
	for _, n := range f.Notifications {
		if slices.Contains(ids, n.ID) {
			here = append(here, n.ID)
		}
	}
	done, _ := f.Acknowledge(here, all, at)
	return done
}

type delivered struct {
	Remote string
	IDs    []string
	At     time.Time
}

func (c *delivered) apply(g *graph) error {
	if c.Remote != "" {
		if n := g.remoteNode(c.Remote); n != nil {
			n.change(func(st *remoteState) { st.notes.MarkDelivered(c.IDs, c.At) })
		}
		return nil
	}
	for _, n := range g.allNotes() {
		if n.has(c.IDs, false) {
			_ = n.change(func(f *notifications.File) error {
				f.MarkDelivered(c.IDs, c.At)
				return nil
			})
		}
	}
	return nil
}

type notificationsPruned struct{ At time.Time }

func (c *notificationsPruned) apply(g *graph) error {
	return g.inbox().told.change(func(f *notifications.File) error {
		f.Prune(g.app.notificationKeep(), c.At)
		return nil
	})
}

func (g *graph) keepTold(f notifications.File) {
	for _, n := range f.Notifications {
		_ = g.keeping(n).change(func(f *notifications.File) error {
			f.Notifications = append(f.Notifications, n)
			return nil
		})
	}
}

func (a *App) notificationKeep() notifications.Keep {
	vals, err := a.Settings()
	if err != nil {
		return notifications.DefaultKeep
	}
	return notifications.Keep{
		Count: vals.Int("notifications.max-kept"),
		For:   time.Duration(vals.Int("notifications.retention-days")) * 24 * time.Hour,
	}
}

func (n *inbox) Key() string { return n.Name() }
