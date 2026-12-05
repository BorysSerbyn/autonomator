package engine

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

// ListNotifications lists this core's notifications ("" in sources) and remotes' copies (Qualified) together.
func (a *App) ListNotifications(sources []string, filter notifications.Filter, limit int) ([]notifications.ListedNotification, error) {
	all := &notifications.File{}
	from := map[string]string{}
	for _, r := range sources {
		path, err := a.notificationsOf(r)
		if err != nil {
			return nil, err
		}
		f, err := notifications.Load(path)
		if err != nil {
			return nil, err
		}
		for _, n := range f.Notifications {
			if r != "" {
				n = Qualified(r, n)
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

// Qualified is a remote's notification as this core shows it: its ID, routine and run qualified by the remote.
func Qualified(r string, n notifications.Notification) notifications.Notification {
	n.ID, n.Routine, n.Run = remote.Join(r, n.ID), remote.Join(r, n.Routine), remote.Join(r, n.Run)
	return n
}

// MarkDelivered records that a frontend showed these notifications; a remote's is delivered on its copy here.
func (a *App) MarkDelivered(ids []string, now time.Time) error {
	byRemote := map[string][]string{}
	for _, id := range ids {
		r, n := remote.Split(id)
		byRemote[r] = append(byRemote[r], n)
	}
	for r, list := range byRemote {
		path, err := a.notificationsOf(r)
		if err != nil {
			return err
		}
		if err := notifications.MarkDelivered(path, list, now); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) notificationsOf(r string) (string, error) {
	if r == "" {
		return a.Layout.Notifications(), nil
	}
	if _, ok := a.Config.Remotes[r]; !ok {
		return "", fmt.Errorf("no remote %q", r)
	}
	return a.Layout.RemoteNotifications(r), nil
}
