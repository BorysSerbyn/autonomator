package notifications

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

const SchemaVersion = 1

const (
	KindFailure     = "failure"
	KindApp         = "app"
	KindRun         = "run"
	kindAcknowledge = "acknowledge"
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
	SchemaVersion int            `json:"schemaVersion"`
	Notifications []Notification `json:"notifications"`
}

type Notification struct {
	ID             string     `json:"id"`
	At             time.Time  `json:"at"`
	Kind           string     `json:"kind" jsonschema:"enum=failure,enum=app,enum=run" desc:"Kind is \"failure\" (a routine, hook or stream that turned red), \"app\"\n(about the app, e.g. an update) or \"run\" (a routine's or hook's own,\nasked for in its run: a plugin's, such as notify_me's, or a program's\nthrough $PA_NOTIFY)."`
	Title          string     `json:"title"`
	Body           string     `json:"body,omitempty"`
	Routine        string     "json:\"routine,omitempty\" desc:\"Routine and Run (a run ID, as in `runs show`) are what it's about, if any.\""
	Run            string     `json:"run,omitempty"`
	Hook           bool       `json:"hook,omitempty" desc:"Hook is true when Routine names a hook, not a routine."`
	Stream         string     `json:"stream,omitempty" desc:"Stream is the stream it's about, if any."`
	Update         bool       `json:"update,omitempty" desc:"Update is true when it's about an update (one installed, or failed):\na click shows the app's updates."`
	Setup          bool       `json:"setup,omitempty" desc:"Setup is true when it's about setup having steps left: a click shows\nthe app's setup."`
	Gaps           bool       `json:"gaps,omitempty" desc:"Gaps is true when it's about a routine's or a hook's gaps (a\ncatch-up's end): a click shows its screen on its gaps."`
	URL            string     "json:\"url,omitempty\" desc:\"URL is a link (http or https) a click on it opens (`notifications\\nopen`: open-url); only kind run has one.\""
	Urgent         bool       `json:"urgent,omitempty" desc:"Urgent breaks through focus modes where the OS allows (macOS\ntime-sensitive, Linux critical urgency)."`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty" desc:"DeliveredAt is when a frontend showed it; absent until then."`
	Acknowledge    bool       "json:\"acknowledge,omitempty\" desc:\"Acknowledge is true when it waits for me to acknowledge it (only kind\\nrun may): frontends show it with an Acknowledge action that runs\\n`notifications ack <id>`, and health is attention (unless something\\nmakes it error) until then.\""
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty" desc:"AcknowledgedAt is when I acknowledged it; absent while it waits."`
}

func (n Notification) Waiting() bool { return n.Acknowledge && n.AcknowledgedAt == nil }

func (n Notification) Source() string {
	if n.Kind == KindRun {
		return SourceRun
	}
	return SourceSystem
}

func (n *Notification) UnmarshalJSON(b []byte) error {
	type plain Notification
	var v struct {
		plain
		Watcher string `json:"watcher"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*n = Notification(v.plain)
	n.Stream = cmp.Or(n.Stream, v.Watcher)
	return nil
}

func (l *ListedNotification) UnmarshalJSON(b []byte) error {
	var listed struct {
		Source  string `json:"source"`
		Waiting bool   `json:"waiting"`
		Remote  string `json:"remote"`
	}
	if err := json.Unmarshal(b, &listed); err != nil {
		return err
	}
	if err := json.Unmarshal(b, &l.Notification); err != nil {
		return err
	}
	l.Source, l.Waiting, l.Remote = listed.Source, listed.Waiting, listed.Remote
	return nil
}

type ListedNotification struct {
	Notification
	Source  string `json:"source" jsonschema:"enum=system,enum=run" desc:"Source is \"system\" (the app's own: a routine, hook or stream that\nturned red; an update; setup) or \"run\" (what a routine or hook asked\nfor in its run)."`
	Waiting bool   `json:"waiting" desc:"Waiting is true while it waits for me to acknowledge it."`
	Remote  string `json:"remote,omitempty" desc:"Remote is the remote that made it (\"\": this core's own)."`
}

type Filter struct {
	Waiting, Acknowledged bool
	Source                string
	Pending               bool
	Before                string
}

func (f *File) List(filter Filter, limit int) []ListedNotification {
	out := []ListedNotification{}
	list := Sorted(f.Notifications)
	if filter.Pending {
		list = slices.Clone(f.Notifications)
		slices.SortStableFunc(list, func(a, b Notification) int { return a.At.Compare(b.At) })
	}
	if filter.Before != "" {
		i := slices.IndexFunc(list, func(n Notification) bool { return n.ID == filter.Before })
		list = list[i+1:]
	}
	for _, n := range list {
		switch {
		case filter.Waiting && !n.Waiting(),
			filter.Acknowledged && (!n.Acknowledge || n.AcknowledgedAt == nil),
			filter.Source != "" && n.Source() != filter.Source,
			filter.Pending && n.DeliveredAt != nil:
			continue
		}
		if limit > 0 && len(out) == limit {
			break
		}
		out = append(out, ListedNotification{Notification: n, Source: n.Source(), Waiting: n.Waiting()})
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

func Add(path string, n Notification, now time.Time, keep Keep) (Notification, error) {
	if n.Kind == KindRun {
		if err := Valid(n.Title, n.Body, n.URL, n.Acknowledge); err != nil {
			return Notification{}, err
		}
	} else {
		n.Acknowledge, n.URL = false, ""
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	n.ID, n.At = now.UTC().Format("20060102T150405")+"-"+hex.EncodeToString(b), now
	n.AcknowledgedAt = nil
	err := update(path, func(f *File) {
		if n.Setup {
			f.Notifications = slices.DeleteFunc(f.Notifications, IsSetup)
		}
		f.Notifications = prune(append(f.Notifications, n), keep, now)
	})
	return n, err
}

func DropSetup(path string) error {
	return update(path, func(f *File) { f.Notifications = slices.DeleteFunc(f.Notifications, IsSetup) })
}

func IsSetup(n Notification) bool { return n.Setup }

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
		return errors.New("body is required with acknowledge")
	}
	if link == "" {
		return nil
	}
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
	kept := []Notification{}
	for _, n := range f.Notifications {
		if n.Kind == kindAcknowledge {
			n.Kind = KindRun
		}
		if n.Kind == KindFailure || n.Kind == KindApp || n.Kind == KindRun {
			kept = append(kept, n)
		}
	}
	f.Notifications = kept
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
