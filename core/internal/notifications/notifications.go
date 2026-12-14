package notifications

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

const SchemaVersion = 1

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
	SchemaVersion int            `json:"schemaVersion"`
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

func (n *Notification) UnmarshalJSON(b []byte) error {
	type plain Notification
	var v struct {
		plain
		Says     said.Text `json:"says"`
		BodySays said.Text `json:"bodySays"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*n = Notification(v.plain)
	if n.Title == "" && !v.Says.IsZero() {
		n.Title = v.Says.String()
	}
	if n.Body == "" && !v.BodySays.IsZero() {
		n.Body = v.BodySays.String()
		if r := []rune(n.Body); len(r) > 240 {
			n.Body = string(r[:240]) + "…"
		}
	}
	return nil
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

func (l *ListedNotification) UnmarshalJSON(b []byte) error {
	if err := l.Notification.UnmarshalJSON(b); err != nil {
		return err
	}
	var listed struct {
		Icon    string `json:"icon"`
		Waiting bool   `json:"waiting"`
		Remote  string `json:"remote"`
	}
	if err := json.Unmarshal(b, &listed); err != nil {
		return err
	}
	l.Icon, l.Waiting, l.Remote = listed.Icon, listed.Waiting, listed.Remote
	return nil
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

const WindowSize = 50

type Window struct {
	Notifications []Notification `json:"notifications"`
	Count         int            `json:"count"`
	Waiting       int            `json:"waiting"`
}

func (f *File) Window() Window {
	byAge := slices.Clone(f.Notifications)
	slices.SortStableFunc(byAge, func(a, b Notification) int { return a.At.Compare(b.At) })
	waiting := slices.DeleteFunc(slices.Clone(byAge), func(n Notification) bool { return !n.Waiting() })
	in := map[string]bool{}
	for _, n := range byAge[max(0, len(byAge)-WindowSize):] {
		in[n.ID] = true
	}
	for _, n := range waiting[:min(len(waiting), WindowSize)] {
		in[n.ID] = true
	}
	w := Window{Notifications: []Notification{}, Count: len(byAge), Waiting: len(waiting)}
	for _, n := range byAge {
		if in[n.ID] {
			w.Notifications = append(w.Notifications, n)
		}
	}
	return w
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

func Add(path string, n Notification, clock func() time.Time, keep Keep) (Notification, error) {
	return AddRun(path, n, clock, keep, 0)
}

func AddRun(path string, n Notification, clock func() time.Time, keep Keep, limit int) (Notification, error) {
	if n.Action == "" {
		n.Target = n.Aimed("show-app")
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	n.AcknowledgedAt = nil
	err := atomicfile.UpdateJSON(path, Load, func(f *File) error {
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
		now := clock()
		n.ID, n.At = now.UTC().Format("20060102T150405")+"-"+hex.EncodeToString(b), now
		f.Notifications = prune(append(f.Notifications, n), keep, now)
		f.SchemaVersion = SchemaVersion
		return nil
	})
	return n, err
}

var errUnchanged = errors.New("unchanged")

func Upsert(path string, n Notification, keep Keep, now time.Time) (changed bool, err error) {
	err = atomicfile.UpdateJSON(path, Load, func(f *File) error {
		i := slices.IndexFunc(f.Notifications, func(x Notification) bool { return x.ID == n.ID })
		switch {
		case i < 0:
			f.Notifications = prune(append(f.Notifications, n), keep, now)
		case reflect.DeepEqual(withDelivery(n, f.Notifications[i].DeliveredAt), f.Notifications[i]):
			return errUnchanged
		default:
			f.Notifications[i] = withDelivery(n, f.Notifications[i].DeliveredAt)
		}
		f.SchemaVersion = SchemaVersion
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return false, nil
	}
	return err == nil, err
}

func withDelivery(n Notification, at *time.Time) Notification {
	n.DeliveredAt = at
	return n
}

func Prune(path string, keep Keep, now time.Time) error {
	f, err := Load(path)
	if err != nil || len(prune(slices.Clone(f.Notifications), keep, now)) == len(f.Notifications) {
		return err
	}
	return update(path, func(f *File) { f.Notifications = prune(f.Notifications, keep, now) })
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

func Acknowledge(path string, ids []string, all bool, now time.Time) ([]Notification, error) {
	done := []Notification{}
	err := atomicfile.UpdateJSON(path, Load, func(f *File) error {
		want := map[string]bool{}
		for _, id := range ids {
			want[id] = true
		}
		for i := range f.Notifications {
			n := &f.Notifications[i]
			if !want[n.ID] && !all {
				continue
			}
			delete(want, n.ID)
			if n.Waiting() {
				t := now
				n.AcknowledgedAt = &t
				done = append(done, *n)
			}
		}
		for _, id := range ids {
			if want[id] {
				return fmt.Errorf("no notification %q", id)
			}
		}
		f.SchemaVersion = SchemaVersion
		return nil
	})
	if err != nil {
		return nil, err
	}
	return done, nil
}

func MarkDelivered(path string, ids []string, now time.Time) error {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	return update(path, func(f *File) {
		for i := range f.Notifications {
			if want[f.Notifications[i].ID] && f.Notifications[i].DeliveredAt == nil {
				t := now
				f.Notifications[i].DeliveredAt = &t
			}
		}
	})
}

func Load(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &File{SchemaVersion: SchemaVersion, Notifications: []Notification{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Notifications == nil {
		f.Notifications = []Notification{}
	}
	return &f, nil
}

func Get(path, id string) (Notification, error) {
	f, err := Load(path)
	if err != nil {
		return Notification{}, err
	}
	for _, n := range f.Notifications {
		if n.ID == id {
			return n, nil
		}
	}
	return Notification{}, fmt.Errorf("no notification %q", id)
}

func update(path string, fn func(*File)) error {
	return atomicfile.UpdateJSON(path, Load, func(f *File) error {
		fn(f)
		f.SchemaVersion = SchemaVersion
		return nil
	})
}

func (n *Notification) Qualify(of func(*string)) {
	for _, s := range []*string{&n.ID, &n.Hook, &n.Run, &n.Stream} {
		of(s)
	}
}
