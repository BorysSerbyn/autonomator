package notifications

import (
	"fmt"
	"slices"
	"time"
)

const (
	MaxWaiting = 20
	MaxPerRun  = 20
)

var ErrRunLimit = fmt.Errorf("a run may ask for at most %d notifications", MaxPerRun)

const DefaultRetention = 30 * 24 * time.Hour

func Admits(kept []Notification, n Notification) error {
	if n.Source != SourceRun || n.Run == "" {
		return nil
	}
	asked := 0
	for _, m := range kept {
		if m.Source == SourceRun && m.Run == n.Run {
			asked++
		}
	}
	if asked >= MaxPerRun {
		return ErrRunLimit
	}
	return nil
}

func Full(hook string, waiting int) error {
	if waiting >= MaxWaiting {
		return fmt.Errorf("%s can't ask for more notifications to acknowledge: %d wait for me to acknowledge them", hook, waiting)
	}
	return nil
}

type Standing struct {
	Notification
	Waiting bool `json:"waiting" desc:"Waiting is true while it waits for me to acknowledge it."`
}

func (n Standing) Acknowledged() bool { return n.Acknowledge && !n.Waiting }

func (n Standing) Pending() bool { return n.DeliveredAt == nil && !n.Acknowledged() }

type File struct {
	Notifications []Standing `json:"notifications"`
}

func (f *File) Get(id string) (Standing, error) {
	if i := f.index(id); i >= 0 {
		return f.Notifications[i], nil
	}
	return Standing{}, fmt.Errorf("no notification %q", id)
}

func (f *File) index(id string) int {
	return slices.IndexFunc(f.Notifications, func(n Standing) bool { return n.ID == id })
}

func (f *File) Waiting() []Standing {
	return slices.DeleteFunc(slices.Clone(f.Notifications), func(n Standing) bool { return !n.Waiting })
}

func (n Notification) Delivers(at *time.Time) bool { return (n.DeliveredAt == nil) != (at == nil) }

func (f *File) MarkDelivered(ids []string, at *time.Time) (marked []string) {
	for i, n := range f.Notifications {
		if n.Delivers(at) && slices.Contains(ids, n.ID) {
			f.Notifications[i].DeliveredAt = at
			marked = append(marked, n.ID)
		}
	}
	return marked
}

func (f *File) Replayed(all []Standing, keep time.Duration, now time.Time) {
	copied := make([]Standing, len(all))
	for i, n := range all {
		n.DeliveredAt = &now
		if was, err := f.Get(n.ID); err == nil {
			n.DeliveredAt = was.DeliveredAt
		}
		copied[i] = n
	}
	f.Notifications = copied
	f.Prune(keep, now)
}

func (f *File) WentOn(all []Standing, keep time.Duration, now time.Time) {
	var newest time.Time
	for _, n := range f.Notifications {
		if n.At.After(newest) {
			newest = n.At
		}
	}
	f.Replayed(all, keep, now)
	for i, n := range f.Notifications {
		if n.At.After(newest) {
			f.Notifications[i].DeliveredAt = nil
		}
	}
}

func (f *File) Heard(n Standing, keep time.Duration, now time.Time) {
	n.DeliveredAt = nil
	if i := f.index(n.ID); i >= 0 {
		n.DeliveredAt = f.Notifications[i].DeliveredAt
		f.Notifications[i] = n
		return
	}
	f.Notifications = append(f.Notifications, n)
	f.Prune(keep, now)
}

func (f *File) Prune(keep time.Duration, now time.Time) {
	f.Notifications = slices.DeleteFunc(f.Notifications, func(n Standing) bool { return !n.Waiting && n.At.Before(now.Add(-keep)) })
}

type Which struct {
	Own    bool   `json:"own,omitempty"`
	Remote string `json:"remote,omitempty"`
	Older  bool   `json:"older,omitempty"`
}

type Filter struct {
	Waiting, Acknowledged bool
	Source                string
	Pending               bool
}

func (filter Filter) passes(n Standing) bool {
	return (!filter.Waiting || n.Waiting) && (!filter.Acknowledged || n.Acknowledged()) &&
		(filter.Source == "" || n.Source == filter.Source) && (!filter.Pending || n.Pending())
}

type ListedNotification struct {
	Standing
	Icon   string `json:"icon" jsonschema:"enum=gear,enum=clock,enum=bolt" desc:"Icon is the icon it's shown with: a clock or a bolt for the section of\nwhat it's about, or of what asked for it in its run, or a gear (the\napp's own)."`
	Remote string `json:"remote,omitempty" desc:"Remote is the remote that made it (\"\": this core's own)."`
}

func (f *File) List(filter Filter, limit int) []ListedNotification {
	var list []Standing
	for _, n := range f.Notifications {
		if n.Notification = n.Readable(); filter.passes(n) {
			list = append(list, n)
		}
	}
	slices.SortStableFunc(list, func(a, b Standing) int { return a.At.Compare(b.At) })
	if !filter.Pending {
		slices.Reverse(list)
		slices.SortStableFunc(list, func(a, b Standing) int { return compareBool(b.Waiting, a.Waiting) })
	}
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	listed := make([]ListedNotification, len(list))
	for i, n := range list {
		listed[i] = ListedNotification{Standing: n}
	}
	return listed
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}
