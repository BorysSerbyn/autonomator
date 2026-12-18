package notifications

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	SourceSystem = "system"
	SourceRun    = "run"
)

type Keep struct {
	Count int
	For   time.Duration
}

var DefaultKeep = Keep{Count: 200, For: 30 * 24 * time.Hour}

type File struct {
	Notifications []Notification `json:"notifications"`
}

type Notification struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Source string    `json:"source" jsonschema:"enum=system,enum=run" desc:"Source is \"system\" (the app's own: something that turned red or recovered, a catch-up's end,\nan app not reopened, an update) or \"run\" (what was asked for in a run:\na plugin's, such as notify_me's, or a program's through $PA_NOTIFY)."`
	Title  string    `json:"title"`
	Body   string    `json:"body,omitempty"`
	runstatus.Target
	Urgent         bool       `json:"urgent,omitempty" desc:"Urgent breaks through focus modes where the OS allows (macOS\ntime-sensitive, Linux critical urgency)."`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty" desc:"DeliveredAt is when a frontend showed it; absent until then."`
	Acknowledge    bool       "json:\"acknowledge,omitempty\" desc:\"Acknowledge is true when it waits for me to acknowledge it (only source\\nrun may): frontends show it with an Acknowledge action that runs\\n`notifications ack <id>`, and health is attention (unless something\\nmakes it error) until then.\""
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty" desc:"AcknowledgedAt is when I acknowledged it; absent while it waits."`
}

func (n Notification) Waiting() bool { return n.Acknowledge && n.AcknowledgedAt == nil }

func (n Notification) Readable() Notification {
	if !slices.Contains(runstatus.Actions, n.Action) || n.Action == "open-url" && Link(n.URL) != nil || n.Action == "show-run" && n.Hook == "" {
		if Link(n.URL) != nil {
			n.URL = ""
		}
		if n.Hook == "" {
			n.Run = ""
		}
		n.Target = n.Aimed("show-app")
	}
	if n.Source != SourceSystem && n.Source != SourceRun {
		n.Source = SourceSystem
	}
	return n
}

type ListedNotification struct {
	Notification
	Icon    string `json:"icon" jsonschema:"enum=gear,enum=clock,enum=bolt" desc:"Icon is the icon it's shown with: a clock or a bolt for the section of\nwhat it's about, or of what asked for it in its run, or a gear (the\napp's own)."`
	Waiting bool   `json:"waiting" desc:"Waiting is true while it waits for me to acknowledge it."`
	Remote  string `json:"remote,omitempty" desc:"Remote is the remote that made it (\"\": this core's own)."`
}

type Filter struct {
	Waiting, Acknowledged bool
	Source                string
	Pending               bool
}

func (f *File) List(filter Filter, limit int) []ListedNotification {
	out := []ListedNotification{}
	list := Sorted(f.Notifications)
	if filter.Pending {
		list = slices.Clone(f.Notifications)
		slices.SortStableFunc(list, func(a, b Notification) int { return a.At.Compare(b.At) })
	}
	for _, n := range list {
		switch {
		case filter.Waiting && !n.Waiting(),
			filter.Acknowledged && (!n.Acknowledge || n.AcknowledgedAt == nil),
			filter.Source != "" && n.Source != filter.Source,
			filter.Pending && n.DeliveredAt != nil:
			continue
		}
		if limit > 0 && len(out) == limit {
			break
		}
		out = append(out, ListedNotification{Notification: n, Waiting: n.Waiting()})
	}
	return out
}

func (f *File) Has(id string) bool {
	return slices.ContainsFunc(f.Notifications, func(n Notification) bool { return n.ID == id })
}

func Sorted(list []Notification) []Notification {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b Notification) int {
		if a.Waiting() != b.Waiting() {
			if a.Waiting() {
				return -1
			}
			return 1
		}
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	return out
}

var ErrRunLimit = errors.New("too many notifications for one run")

const MaxWaiting = 20

func (f *File) Full(hook string) error {
	n := 0
	for _, x := range f.Notifications {
		if x.Waiting() && x.Hook == hook {
			n++
		}
	}
	if n < MaxWaiting {
		return nil
	}
	return fmt.Errorf("%d notifications of %s are waiting to be acknowledged: it can't ask for more until some are", MaxWaiting, hook)
}

func New(n Notification, now time.Time) Notification {
	if n.Action == "" {
		n.Target = n.Aimed("show-app")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	n.ID, n.At, n.AcknowledgedAt = now.UTC().Format("20060102T150405")+"-"+hex.EncodeToString(b), now, nil
	return n
}

func (f *File) Add(n Notification, keep Keep, limit int) error {
	if limit > 0 && n.Run != "" {
		count := 0
		for _, x := range f.Notifications {
			if x.Source == SourceRun && x.Run == n.Run {
				count++
			}
		}
		if count >= limit {
			return fmt.Errorf("%w: a run may ask for %d", ErrRunLimit, limit)
		}
	}
	if n.Waiting() {
		if err := f.Full(n.Hook); err != nil {
			return err
		}
	}
	i := len(f.Notifications)
	for i > 0 && f.Notifications[i-1].At.After(n.At) {
		i--
	}
	f.Notifications = prune(slices.Insert(f.Notifications, i, n), keep, n.At)
	return nil
}

func (f *File) Upsert(list []Notification, keep Keep, now time.Time) (changed bool) {
	for _, n := range list {
		i := slices.IndexFunc(f.Notifications, func(x Notification) bool { return x.ID == n.ID })
		switch {
		case i < 0:
			f.Notifications = append(f.Notifications, n)
		case reflect.DeepEqual(withDelivery(n, f.Notifications[i].DeliveredAt), f.Notifications[i]):
			continue
		default:
			f.Notifications[i] = withDelivery(n, f.Notifications[i].DeliveredAt)
		}
		changed = true
	}
	if changed {
		f.Notifications = prune(f.Notifications, keep, now)
	}
	return changed
}

func withDelivery(n Notification, at *time.Time) Notification {
	n.DeliveredAt = at
	return n
}

func (f *File) Prune(keep Keep, now time.Time) {
	f.Notifications = prune(f.Notifications, keep, now)
}

func Valid(title, body, link string, acknowledge bool) error {
	if strings.TrimSpace(title) == "" {
		return errors.New("title is required")
	}
	if acknowledge && strings.TrimSpace(body) == "" {
		return errors.New("body is required with acknowledge: say what it's about, in full if need be")
	}
	if link == "" {
		return nil
	}
	return Link(link)
}

func Link(link string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("url %q isn't an http or https link", link)
	}
	return nil
}

func prune(list []Notification, keep Keep, now time.Time) []Notification {
	cutoff := now.Add(-keep.For)
	others := 0
	for _, x := range list {
		if !x.Waiting() && x.At.After(cutoff) {
			others++
		}
	}
	kept := list[:0]
	for _, x := range list {
		switch {
		case x.Waiting():
			kept = append(kept, x)
		case !x.At.After(cutoff):
		case others > keep.Count:
			others--
		default:
			kept = append(kept, x)
		}
	}
	return kept
}

func (f *File) Waiting() []Notification {
	out := []Notification{}
	for _, n := range f.Notifications {
		if n.Waiting() {
			out = append(out, n)
		}
	}
	return out
}

func (f *File) Acknowledge(ids []string, all bool, now time.Time) ([]Notification, error) {
	done := []Notification{}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	for _, id := range ids {
		if !f.Has(id) {
			return nil, fmt.Errorf("no notification %q", id)
		}
	}
	for i := range f.Notifications {
		n := &f.Notifications[i]
		if (want[n.ID] || all) && n.Waiting() {
			t := now
			n.AcknowledgedAt = &t
			done = append(done, *n)
		}
	}
	return done, nil
}

func (f *File) MarkDelivered(ids []string, now time.Time) {
	for i := range f.Notifications {
		if slices.Contains(ids, f.Notifications[i].ID) && f.Notifications[i].DeliveredAt == nil {
			t := now
			f.Notifications[i].DeliveredAt = &t
		}
	}
}

func (f *File) Get(id string) (Notification, error) {
	for _, n := range f.Notifications {
		if n.ID == id {
			return n, nil
		}
	}
	return Notification{}, fmt.Errorf("no notification %q", id)
}

func (n *Notification) Qualify(of func(*string)) {
	for _, s := range []*string{&n.ID, &n.Hook, &n.Run, &n.Stream} {
		of(s)
	}
}

func SystemBody(s string) string {
	if r := []rune(s); len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return s
}
