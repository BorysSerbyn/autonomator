package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

type notesAsked struct{ Remote string }

func (q *notesAsked) answer(_ context.Context, g *graph) (any, error) {
	if q.Remote != "" {
		if n := g.remoteNode(q.Remote); n != nil {
			return n.notes(), nil
		}
		return &notifications.File{}, nil
	}
	return g.notes().own(), nil
}

func (a *App) notesOf(remote string) (*notifications.File, error) {
	return answered[*notifications.File](a, &notesAsked{Remote: remote})
}

func (a *App) Notifications() (*notifications.File, error) { return a.notesOf("") }

func (a *App) ChangeNotifications(change func(f *notifications.File) error) error {
	return a.own(func(g *graph) error { return g.changeNotes(change) })
}

func (a *App) notify(n notifications.Notification, limit int, now time.Time) (notifications.Notification, error) {
	n = notifications.New(n, now)
	return n, a.change(&notified{Notification: n, Limit: limit})
}

type notified struct {
	Notification notifications.Notification
	Limit        int
}

func (c *notified) Apply(g *graph) error {
	return g.changeNotes(func(f *notifications.File) error {
		return f.Add(c.Notification, notificationKeep(g.current().Layout), c.Limit)
	})
}

type acknowledged struct {
	IDs []string
	All bool
	At  time.Time
}

func (c *acknowledged) Apply(g *graph) error {
	return g.changeNotes(func(f *notifications.File) error {
		_, err := f.Acknowledge(c.IDs, c.All, c.At)
		return err
	})
}

type delivered struct {
	Remote string
	IDs    []string
	At     time.Time
}

func (c *delivered) Apply(g *graph) error {
	if c.Remote != "" {
		if n := g.remoteNode(c.Remote); n != nil {
			n.change(func(st *remoteState) { st.notes.MarkDelivered(c.IDs, c.At) })
		}
		return nil
	}
	return g.changeNotes(func(f *notifications.File) error {
		f.MarkDelivered(c.IDs, c.At)
		return nil
	})
}

type notificationsPruned struct{ At time.Time }

func (c *notificationsPruned) Apply(g *graph) error {
	return g.changeNotes(func(f *notifications.File) error {
		f.Prune(notificationKeep(g.current().Layout), c.At)
		return nil
	})
}

func (g *graph) changeNotes(change func(f *notifications.File) error) error {
	if err := g.notes().change(change); err != nil {
		return err
	}
	g.countWaiting()
	return nil
}

func (g *graph) countWaiting() {
	f := g.notes().own()
	for _, o := range g.owners() {
		if x, ok := o.(*automation); ok {
			x.waiting.Store(int32(f.WaitingFor(x.name)))
		}
	}
}
