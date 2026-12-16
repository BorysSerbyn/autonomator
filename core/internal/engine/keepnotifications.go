package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func notificationKeep(files Layout) notifications.Keep {
	vals, err := (settings.Store{Path: files.Config()}).Values()
	if err != nil {
		return notifications.DefaultKeep
	}
	return notifications.Keep{
		Count: vals.Int("notifications.max-kept"),
		For:   time.Duration(vals.Int("notifications.retention-days")) * 24 * time.Hour,
	}
}

const notesKey = "notifications:"

func (l Layout) notes(remote string) (*notifications.File, error) {
	s, err := atomicfile.ReadStates(l.State())
	if err != nil {
		return nil, err
	}
	f, err := atomicfile.Load[notifications.File](s, notesKey+remote)
	return &f, err
}

func (a *App) Notifications() (*notifications.File, error) { return a.Layout.notes("") }

func (l Layout) changeNotes(remote string, change func(f *notifications.File) error) error {
	f, err := l.notes(remote)
	if err != nil {
		return err
	}
	if err := change(f); err != nil {
		return err
	}
	return atomicfile.Save(l.State(), map[string]*notifications.File{notesKey + remote: f})
}

func (a *App) notify(n notifications.Notification, limit int, now time.Time) (notifications.Notification, error) {
	n = notifications.New(n, now)
	return n, a.change(&notified{Notification: n, Limit: limit})
}

type notified struct {
	Notification notifications.Notification
	Limit        int
}

func (c *notified) Apply(a *App) error {
	return a.Layout.changeNotes("", func(f *notifications.File) error {
		return f.Add(c.Notification, notificationKeep(a.Layout), c.Limit)
	})
}

type acknowledged struct {
	Remote string
	IDs    []string
	All    bool
	At     time.Time
}

func (c *acknowledged) Apply(a *App) error {
	return a.Layout.changeNotes(c.Remote, func(f *notifications.File) error {
		_, err := f.Acknowledge(c.IDs, c.All, c.At)
		return err
	})
}

type delivered struct {
	Remote string
	IDs    []string
	At     time.Time
}

func (c *delivered) Apply(a *App) error {
	return a.Layout.changeNotes(c.Remote, func(f *notifications.File) error {
		f.MarkDelivered(c.IDs, c.At)
		return nil
	})
}

type notificationsPruned struct{ At time.Time }

func (c *notificationsPruned) Apply(a *App) error {
	return a.Layout.changeNotes("", func(f *notifications.File) error {
		f.Prune(notificationKeep(a.Layout), c.At)
		return nil
	})
}

func systemBody(s string) string {
	if r := []rune(s); len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return s
}
