package engine

import (
	"context"
	"io"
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
	return g.top().own(), nil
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

type notified struct {
	Notification notifications.Notification
}

func (c *notified) Apply(g *graph) error {
	return g.changeNotes(func(f *notifications.File) error {
		return f.Add(c.Notification, notificationKeep(g.current().Layout))
	})
}

type acknowledgeAct struct {
	IDs []string
	All bool
	At  time.Time
}

func (x *acknowledgeAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	done, err := d.live.top().own().Acknowledge(x.IDs, x.All, x.At)
	if err != nil || len(done) == 0 {
		return done, err
	}
	err = d.live.apply(changing(func(g *graph) error {
		return g.changeNotes(func(f *notifications.File) (err error) {
			done, err = f.Acknowledge(x.IDs, x.All, x.At)
			return err
		})
	}))
	return done, err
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
	return g.top().change(change)
}
