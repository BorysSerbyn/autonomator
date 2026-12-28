package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type notificationsAsked struct{ notifications.Which }

func (q *notificationsAsked) answer(_ context.Context, g *graph) (any, error) {
	return g.notifications.partNow(q.Which)
}

func (c *Client) Notifications(which notifications.Which) (*notifications.File, error) {
	return answered[*notifications.File](c, &notificationsAsked{which})
}

func (c *Client) ListNotifications(from runstatus.Whose, filter notifications.Filter, limit int) ([]notifications.ListedNotification, error) {
	f, err := c.Notifications(toList(filter, from))
	if err != nil {
		return nil, err
	}
	return listingOf(f, filter, limit), nil
}

func (c *Client) WatchListedNotifications(ctx context.Context, from runstatus.Whose, filter notifications.Filter, limit int, each func([]notifications.ListedNotification, error)) {
	follow(ctx, c, askNotifications, toList(filter, from), silentUntilThereAreNews, func(why error) { each(nil, why) },
		func(f *notifications.File) { each(listingOf(f, filter, limit), nil) })
}

func toList(filter notifications.Filter, from runstatus.Whose) notifications.Which {
	return notifications.Which{Whose: from, Older: !filter.Pending && !filter.Waiting}
}

func listingOf(f *notifications.File, filter notifications.Filter, limit int) []notifications.ListedNotification {
	list := f.List(filter, limit)
	for i := range list {
		list[i].Remote, _ = remote.Split(list[i].ID)
	}
	return list
}

func (c *Client) MarkDelivered(ids []string, at *time.Time) (marked []string, err error) {
	byRemote, done := map[string][]string{}, map[string][]string{}
	for _, id := range ids {
		r, n := remote.Split(id)
		byRemote[r] = append(byRemote[r], n)
	}
	for r, ids := range byRemote {
		applied, err := asApplied(c, &delivered{Remote: r, IDs: ids, At: at})
		if err != nil {
			return nil, err
		}
		done[r] = applied.Marked
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		r, n := remote.Split(id)
		return !slices.Contains(done[r], n)
	}), nil
}
