package engine

import (
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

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
	list := all.List(filter, limit)
	for i := range list {
		list[i].Remote = from[list[i].ID]
	}
	return list, nil
}

func (a *App) notificationsOf(r string) ([]notifications.Notification, error) {
	path := a.Layout.Notifications()
	if r != "" {
		if _, ok := a.Config.Remotes[r]; !ok {
			return nil, fmt.Errorf("no remote %q", r)
		}
		path = a.Layout.RemoteNotifications(r)
	}
	f, err := notifications.Load(path)
	if err != nil {
		return nil, err
	}
	for i := range f.Notifications {
		f.Notifications[i] = f.Notifications[i].Readable()
		if r != "" {
			f.Notifications[i] = Qualified(r, f.Notifications[i])
		}
	}
	return f.Notifications, nil
}

func Qualified(r string, n notifications.Notification) notifications.Notification {
	n.Qualify(func(s *string) { *s = remote.Join(r, *s) })
	return n
}

func (a *App) MarkDelivered(ids []string, now time.Time) error {
	byRemote := map[string][]string{}
	for _, id := range ids {
		r, n := remote.Split(id)
		byRemote[r] = append(byRemote[r], n)
	}
	for r, ids := range byRemote {
		path := a.Layout.Notifications()
		if r != "" {
			if _, ok := a.Config.Remotes[r]; !ok {
				continue
			}
			path = a.Layout.RemoteNotifications(r)
		}
		if err := notifications.MarkDelivered(path, ids, now); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) AcknowledgedOn(r string, ids []string, at time.Time) error {
	if _, ok := a.Config.Remotes[r]; !ok {
		return fmt.Errorf("no remote %q", r)
	}
	path := a.Layout.RemoteNotifications(r)
	f, err := notifications.Load(path)
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !f.Has(id) })
	if len(kept) == 0 {
		return nil
	}
	_, err = notifications.Acknowledge(path, kept, false, at)
	return err
}
