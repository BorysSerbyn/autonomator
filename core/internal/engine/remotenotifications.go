package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

type shownMark struct {
	UpTo time.Time `json:"upTo"`
}

// ListNotifications lists this core's notifications ("" in sources) and remotes' snapshots (Qualified) together; a remote's is pending when it was made after its mark.
func (a *App) ListNotifications(sources []string, filter notifications.Filter, limit int) ([]notifications.ListedNotification, error) {
	all := &notifications.File{}
	from := map[string]string{}
	for _, r := range sources {
		list, err := a.notificationsOf(r)
		if err != nil {
			return nil, err
		}
		for _, n := range list {
			if r != "" {
				from[n.ID] = r
			}
			all.Notifications = append(all.Notifications, n)
		}
	}
	if filter.Before != "" && !all.Has(filter.Before) {
		return nil, fmt.Errorf("no notification %q", filter.Before)
	}
	list := all.List(filter, limit)
	for i := range list {
		list[i].Remote = from[list[i].ID]
	}
	return list, nil
}

func (a *App) notificationsOf(r string) ([]notifications.Notification, error) {
	if r == "" {
		f, err := notifications.Load(a.Layout.Notifications())
		if err != nil {
			return nil, err
		}
		return f.Notifications, nil
	}
	if _, ok := a.Config.Remotes[r]; !ok {
		return nil, fmt.Errorf("no remote %q", r)
	}
	w, _ := readJSON[notifications.Window](a.Layout.RemoteNotifications(r))
	mark := shownUpTo(a.Layout, r)
	for i, n := range w.Notifications {
		n = Qualified(r, n)
		n.DeliveredAt = nil
		if !n.At.After(mark) {
			n.DeliveredAt = &mark
		}
		w.Notifications[i] = n
	}
	return w.Notifications, nil
}

// Qualified is a remote's notification as this core shows it: its ID, routine and run qualified by the remote.
func Qualified(r string, n notifications.Notification) notifications.Notification {
	n.ID, n.Routine, n.Run = remote.Join(r, n.ID), remote.Join(r, n.Routine), remote.Join(r, n.Run)
	return n
}

// MarkDelivered records that a frontend showed these notifications; for a remote's, its mark moves up to them.
func (a *App) MarkDelivered(ids []string, now time.Time) error {
	var mine []string
	upTo := map[string]time.Time{}
	for _, id := range ids {
		r, n := remote.Split(id)
		if r == "" {
			mine = append(mine, id)
			continue
		}
		if _, ok := a.Config.Remotes[r]; !ok {
			return fmt.Errorf("no remote %q", r)
		}
		w, _ := readJSON[notifications.Window](a.Layout.RemoteNotifications(r))
		for _, x := range w.Notifications {
			if x.ID == n && x.At.After(upTo[r]) {
				upTo[r] = x.At
			}
		}
	}
	for r, t := range upTo {
		if err := moveShown(a.Layout, r, t); err != nil {
			return err
		}
	}
	if len(mine) == 0 {
		return nil
	}
	return notifications.MarkDelivered(a.Layout.Notifications(), mine, now)
}

func readJSON[T any](path string) (*T, error) {
	v := new(T)
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, v)
	}
	return v, nil
}

func shownUpTo(l Layout, r string) time.Time {
	m, _ := readJSON[shownMark](l.RemoteShown(r))
	return m.UpTo
}

func moveShown(l Layout, r string, to time.Time) error {
	return atomicfile.UpdateJSON(l.RemoteShown(r), readJSON[shownMark], func(m *shownMark) error {
		if to.After(m.UpTo) {
			m.UpTo = to
		}
		return nil
	})
}
