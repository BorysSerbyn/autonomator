package engine

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

// ListNotifications lists the notifications of each source named ("": this core's own; else a remote's
// copies, with their IDs, routines and runs qualified by it) together, as notifications.File.List does.
func (a *App) ListNotifications(sources []string, filter notifications.Filter, limit int) ([]notifications.ListedNotification, error) {
	all := &notifications.File{}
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
				n.ID, n.Routine, n.Run = qualified(r, n.ID), qualified(r, n.Routine), qualified(r, n.Run)
			}
			all.Notifications = append(all.Notifications, n)
		}
	}
	list := all.List(filter, limit)
	for i := range list {
		list[i].Remote, _ = remote.Split(list[i].ID)
	}
	return list, nil
}

// MarkDelivered records that a frontend showed these notifications; a remote's (<remote>:<id>) is
// delivered on this core's copy.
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

func qualified(r, name string) string {
	if name == "" {
		return ""
	}
	return r + ":" + name
}
