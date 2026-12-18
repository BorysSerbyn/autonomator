package notifications

import (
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
	if n.Source == SourceRun && n.Run != "" && f.count(func(m Notification) bool { return m.Source == SourceRun && m.Run == n.Run }) >= MaxPerRun {
		return ErrRunLimit
	}
	if n.Waiting() {
		if err := f.Full(n.Hook); err != nil {
			return err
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

func (f *File) Replayed(all []Notification, keep Keep, now time.Time) {
	copied := make([]Notification, len(all))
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

func (f *File) Heard(n Notification, keep Keep, now time.Time) {
	n.DeliveredAt = nil
	if i := f.index(n.ID); i >= 0 {
		n.DeliveredAt = f.Notifications[i].DeliveredAt
		f.Notifications[i] = n
		return
	}
	f.Notifications = append(f.Notifications, n)
	f.Prune(keep, now)
}

func (f *File) Prune(keep Keep, now time.Time) {
	recent, oldest := 0, now.Add(-keep.For)
	kept := make([]Notification, 0, len(f.Notifications))
	for _, n := range slices.Backward(f.Notifications) {
		switch {
		case n.Waiting():
		case recent < keep.Count && !n.At.Before(oldest):
			recent++
		default:
			continue
		}
		kept = append(kept, n)
	}
	slices.Reverse(kept)
	f.Notifications = kept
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
	var list []Notification
	for _, n := range f.Notifications {
		if n = n.Readable(); filter.passes(n) {
			list = append(list, n)
		}
	}
	slices.SortStableFunc(list, func(a, b Notification) int { return a.At.Compare(b.At) })
	if !filter.Pending {
		slices.Reverse(list)
		slices.SortStableFunc(list, func(a, b Notification) int { return compareBool(b.Waiting(), a.Waiting()) })
	}
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	listed := make([]ListedNotification, len(list))
	for i, n := range list {
		listed[i] = ListedNotification{Notification: n, Waiting: n.Waiting()}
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
