package engine

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
)

type shown struct {
	Delivered map[string]time.Time `json:"delivered"`
}

func (a *App) ListNotifications(sources []string, filter notifications.Filter, limit int) ([]notifications.ListedNotification, error) {
	all := &notifications.File{}
	from := map[string]string{}
	for _, r := range sources {
		list, err := a.notificationsOf(r, !filter.Pending)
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

func (a *App) notificationsOf(r string, toTheGap bool) ([]notifications.Notification, error) {
	if r == "" {
		f, err := notifications.Load(a.Layout.Notifications())
		if err != nil {
			return nil, err
		}
		for i := range f.Notifications {
			f.Notifications[i] = f.Notifications[i].Readable()
		}
		return f.Notifications, nil
	}
	if _, ok := a.Config.Remotes[r]; !ok {
		return nil, fmt.Errorf("no remote %q", r)
	}
	w, _ := readJSON[notifications.Window](a.Layout.RemoteNotifications(r))
	list := w.Notifications
	if toTheGap {
		list = upToGap(*w)
	}
	here := a.shownHere(r)
	for i := range list {
		list[i] = here(list[i].Readable())
	}
	return list, nil
}

func upToGap(w notifications.Window) []notifications.Notification {
	f := notifications.File{Notifications: w.Notifications}
	if len(f.Waiting()) >= w.Waiting {
		return w.Notifications
	}
	newest := slices.SortedFunc(slices.Values(w.Notifications), func(a, b notifications.Notification) int { return b.At.Compare(a.At) })
	newest = newest[:min(len(newest), notifications.WindowSize)]
	return slices.DeleteFunc(newest, func(n notifications.Notification) bool { return !n.Waiting() })
}

func (a *App) FromRemote(r string, list []notifications.ListedNotification) []notifications.ListedNotification {
	list = slices.DeleteFunc(list, func(l notifications.ListedNotification) bool { return notifications.IsSetup(l.Notification) })
	here := a.shownHere(r)
	for i := range list {
		list[i].Notification, list[i].Remote = here(list[i].Notification.Readable()), r
	}
	return list
}

func (a *App) shownHere(r string) func(notifications.Notification) notifications.Notification {
	c := a.RemoteCache(r)
	var session time.Time
	if c.Hello != nil {
		session = c.Hello.StartedAt
	}
	since := c.Since
	s, _ := readJSON[shown](a.Layout.RemoteShown(r))
	return func(n notifications.Notification) notifications.Notification {
		n.DeliveredAt = nil
		if t, ok := s.Delivered[n.ID]; ok {
			n.DeliveredAt = &t
		} else if !n.At.After(session) {
			n.DeliveredAt = &since
		}
		return Qualified(r, n)
	}
}

func Qualified(r string, n notifications.Notification) notifications.Notification {
	n.Qualify(func(s *string) { *s = remote.Join(r, *s) })
	return n
}

func (a *App) MarkDelivered(ids []string, now time.Time) error {
	var mine []string
	theirs := map[string][]string{}
	for _, id := range ids {
		if r, n := remote.Split(id); r != "" {
			theirs[r] = append(theirs[r], n)
		} else {
			mine = append(mine, id)
		}
	}
	held := map[string]map[string]bool{}
	for _, r := range slices.Sorted(maps.Keys(theirs)) {
		in, err := a.heldOn(r, theirs[r])
		if err != nil {
			return err
		}
		held[r] = in
	}
	for r, in := range held {
		if err := a.deliveredOn(r, in, theirs[r], now); err != nil {
			return err
		}
	}
	if len(mine) == 0 {
		return nil
	}
	return notifications.MarkDelivered(a.Layout.Notifications(), mine, now)
}

func (a *App) heldOn(r string, ids []string) (map[string]bool, error) {
	if _, ok := a.Config.Remotes[r]; !ok {
		return nil, fmt.Errorf("no remote %q", r)
	}
	w, _ := readJSON[notifications.Window](a.Layout.RemoteNotifications(r))
	in := map[string]bool{}
	for _, n := range w.Notifications {
		in[n.ID] = true
	}
	for _, id := range ids {
		if !in[id] {
			return nil, fmt.Errorf("no notification %q in what %s last gave", remote.Join(r, id), r)
		}
	}
	return in, nil
}

func (a *App) deliveredOn(r string, in map[string]bool, ids []string, now time.Time) error {
	return atomicfile.UpdateJSON(a.Layout.RemoteShown(r), readJSON[shown], func(s *shown) error {
		if s.Delivered == nil {
			s.Delivered = map[string]time.Time{}
		}
		maps.DeleteFunc(s.Delivered, func(id string, _ time.Time) bool { return !in[id] })
		for _, id := range ids {
			if _, ok := s.Delivered[id]; !ok {
				s.Delivered[id] = now
			}
		}
		return nil
	})
}

func readJSON[T any](path string) (*T, error) {
	v := new(T)
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, v)
	}
	return v, nil
}
