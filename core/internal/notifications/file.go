package notifications

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	MaxWaiting = 20
	MaxPerRun  = 20
)

var ErrRunLimit = fmt.Errorf("a run may ask for at most %d notifications", MaxPerRun)

type Keep struct {
	Count int
	For   time.Duration
}

var DefaultKeep = Keep{Count: 200, For: 30 * 24 * time.Hour}

type File struct {
	Notifications []Notification `json:"notifications"`
}

func (f *File) Get(id string) (Notification, error) {
	if i := f.index(id); i >= 0 {
		return f.Notifications[i], nil
	}
	return Notification{}, fmt.Errorf("no notification %q", id)
}

func (f *File) index(id string) int {
	return slices.IndexFunc(f.Notifications, func(n Notification) bool { return n.ID == id })
}

func (f *File) Add(n Notification, keep Keep) error {
	if f.index(n.ID) >= 0 {
		return fmt.Errorf("a notification %q is recorded already", n.ID)
	}
	if n.Source == SourceRun && n.Run != "" && f.count(func(m Notification) bool { return m.Source == SourceRun && m.Run == n.Run }) >= MaxPerRun {
		return ErrRunLimit
	}
	if n.Waiting() {
		if err := f.Full(n.Hook); err != nil {
			return err
		}
	}
	for _, kept := range f.Notifications {
		if kept.At.After(n.At) {
			n.At = kept.At
		}
	}
	f.Notifications = append(f.Notifications, n)
	f.Prune(keep, n.At)
	return nil
}

func (f *File) count(of func(Notification) bool) int {
	c := 0
	for _, n := range f.Notifications {
		if of(n) {
			c++
		}
	}
	return c
}

func (f *File) Full(hook string) error {
	if waiting := f.count(func(n Notification) bool { return n.Waiting() && n.Hook == hook }); waiting >= MaxWaiting {
		return fmt.Errorf("%s can't ask for more notifications to acknowledge: %d wait for me to acknowledge them", hook, waiting)
	}
	return nil
}

func (f *File) Waiting() []Notification {
	return slices.DeleteFunc(append([]Notification{}, f.Notifications...), func(n Notification) bool { return !n.Waiting() })
}

func (f *File) Acknowledge(ids []string, all bool, now time.Time) ([]Notification, error) {
	var unknown []error
	for _, id := range ids {
		if _, err := f.Get(id); err != nil {
			unknown = append(unknown, err)
		}
	}
	if len(unknown) > 0 {
		return nil, errors.Join(unknown...)
	}
	done := []Notification{}
	for i, n := range f.Notifications {
		if n.Waiting() && (all || slices.Contains(ids, n.ID)) {
			f.Notifications[i].AcknowledgedAt = &now
			done = append(done, f.Notifications[i])
		}
	}
	return done, nil
}

func (f *File) MarkDelivered(ids []string, now time.Time) {
	for i, n := range f.Notifications {
		if n.DeliveredAt == nil && slices.Contains(ids, n.ID) {
			f.Notifications[i].DeliveredAt = &now
		}
	}
}

func (f *File) Heard(list []Notification, replayed bool, keep Keep, now time.Time) {
	for _, n := range list {
		n.DeliveredAt = nil
		if replayed {
			n.DeliveredAt = &now
		}
		if i := f.index(n.ID); i >= 0 {
			n.DeliveredAt = f.Notifications[i].DeliveredAt
			f.Notifications[i] = n
			continue
		}
		f.Notifications = append(f.Notifications, n)
	}
	f.Prune(keep, now)
}

func (f *File) Prune(keep Keep, now time.Time) {
	var recent []int
	for i, n := range f.Notifications {
		if !n.Waiting() && (keep.For <= 0 || !n.At.Before(now.Add(-keep.For))) {
			recent = append(recent, i)
		}
	}
	slices.SortFunc(recent, f.newestFirst)
	if keep.Count > 0 && len(recent) > keep.Count {
		recent = recent[:keep.Count]
	}
	keepAt := make([]bool, len(f.Notifications))
	for _, i := range recent {
		keepAt[i] = true
	}
	kept := f.Notifications[:0:0]
	for i, n := range f.Notifications {
		if n.Waiting() || keepAt[i] {
			kept = append(kept, n)
		}
	}
	f.Notifications = kept
}

func (f *File) newestFirst(a, b int) int {
	return cmp.Or(f.Notifications[b].At.Compare(f.Notifications[a].At), b-a)
}

type Filter struct {
	Waiting, Acknowledged bool
	Source                string
	Pending               bool
}

func (filter Filter) passes(n Notification) bool {
	return (!filter.Waiting || n.Waiting()) && (!filter.Acknowledged || n.AcknowledgedAt != nil) &&
		(filter.Source == "" || n.Source == filter.Source) && (!filter.Pending || n.DeliveredAt == nil && n.AcknowledgedAt == nil)
}

type ListedNotification struct {
	Notification
	Icon    string `json:"icon" jsonschema:"enum=gear,enum=clock,enum=bolt" desc:"Icon is the icon it's shown with: a clock or a bolt for the section of\nwhat it's about, or of what asked for it in its run, or a gear (the\napp's own)."`
	Waiting bool   `json:"waiting" desc:"Waiting is true while it waits for me to acknowledge it."`
	Remote  string `json:"remote,omitempty" desc:"Remote is the remote that made it (\"\": this core's own)."`
}

func (f *File) List(filter Filter, limit int) []ListedNotification {
	var order []int
	for i, n := range f.Notifications {
		if filter.passes(n.Readable()) {
			order = append(order, i)
		}
	}
	slices.SortFunc(order, func(a, b int) int {
		if filter.Pending {
			return f.newestFirst(b, a)
		}
		return cmp.Or(compareBool(f.Notifications[b].Waiting(), f.Notifications[a].Waiting()), f.newestFirst(a, b))
	})
	if limit > 0 && len(order) > limit {
		order = order[:limit]
	}
	list := make([]ListedNotification, len(order))
	for i, at := range order {
		n := f.Notifications[at].Readable()
		list[i] = ListedNotification{Notification: n, Waiting: n.Waiting()}
	}
	return list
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
