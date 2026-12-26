package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

func (c *Client) ListNotifications(sources []string, filter notifications.Filter, limit int) ([]notifications.ListedNotification, error) {
	all := &notifications.File{}
	from := map[string]string{}
	for _, r := range sources {
		list, err := c.notificationsOf(r, !filter.Pending && !filter.Waiting)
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

func (c *Client) notificationsOf(r string, all bool) ([]notifications.Standing, error) {
	f, err := c.notesOf(r, all)
	if err != nil {
		return nil, err
	}
	if r != "" {
		for i := range f.Notifications {
			f.Notifications[i].Qualify(func(s *string) { *s = remote.Join(r, *s) })
		}
	}
	return f.Notifications, nil
}

func (c *Client) MarkDelivered(ids []string, now time.Time) error {
	byRemote := map[string][]string{}
	for _, id := range ids {
		r, n := remote.Split(id)
		byRemote[r] = append(byRemote[r], n)
	}
	for r, ids := range byRemote {
		if err := c.asks(&delivered{Remote: r, IDs: ids, At: now}); err != nil {
			return err
		}
	}
	return nil
}
