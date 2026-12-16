package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

type notesAsked struct{ Remote string }

func (q *notesAsked) answer(_ context.Context, g *graph) (any, error) {
	return g.notes().notesOf(q.Remote), nil
}

func (a *App) notesOf(remote string) (*notifications.File, error) {
	return answered[*notifications.File](a, &notesAsked{Remote: remote})
}

func (a *App) Notifications() (*notifications.File, error) { return a.notesOf("") }

func (a *App) ChangeNotifications(remote string, change func(f *notifications.File) error) error {
	return a.own(func(g *graph) error { return g.notes().changeNotes(remote, change) })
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
	return g.notes().changeNotes("", func(f *notifications.File) error {
		return f.Add(c.Notification, notificationKeep(g.current().Layout), c.Limit)
	})
}

type acknowledged struct {
	Remote string
	IDs    []string
	All    bool
	At     time.Time
}

func (c *acknowledged) Apply(g *graph) error {
	return g.notes().changeNotes(c.Remote, func(f *notifications.File) error {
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
	return g.notes().changeNotes(c.Remote, func(f *notifications.File) error {
		f.MarkDelivered(c.IDs, c.At)
		return nil
	})
}

type notificationsPruned struct{ At time.Time }

func (c *notificationsPruned) Apply(g *graph) error {
	return g.notes().changeNotes("", func(f *notifications.File) error {
		f.Prune(notificationKeep(g.current().Layout), c.At)
		return nil
	})
}

type mirrored struct {
	Remote        string
	Notifications []notifications.Notification
	At            time.Time
}

func (c *mirrored) Apply(g *graph) error {
	return g.notes().changeNotes(c.Remote, func(f *notifications.File) error {
		f.Upsert(c.Notifications, notificationKeep(g.current().Layout), c.At)
		return nil
	})
}

type remoteForgotten struct{ Name string }

func (c *remoteForgotten) Apply(g *graph) error {
	g.notes().setNotes(func(m map[string]notifications.File) { delete(m, c.Name) })
	return nil
}
