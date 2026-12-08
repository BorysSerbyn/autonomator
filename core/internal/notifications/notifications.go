// Package notifications keeps the app's own notifications (a routine,
// hook or watcher that turned red; updates; setup with steps left) for
// frontends to deliver. The core only records them; frontends ask for the pending ones
// (`autono notifications list --pending --json`), show them (autonomator-ui
// as desktop notifications), mark them delivered, and on a click run
// `autono notifications open <id>`, which says what to show: the run,
// routine, hook or watcher it's about, or the app.
//
// It also keeps the notifications a routine or hook asked the app for in
// its run (kind run: a plugin's, through pluginapi.Host.Notify, or a
// program's, through $PA_NOTIFY): one may carry a link, which a click opens,
// and one may wait until I acknowledge it (Acknowledge), never pruned while
// it waits.
//
// Every one is listed in one order (Sorted): those waiting to be
// acknowledged first, then the rest, each newest first; and each has a
// source (Source): the system's (the app's own: kinds failure and app) or a
// run's (kind run: what a routine or hook asked for).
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
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

// SchemaVersion is the notifications file's format version.
const SchemaVersion = 1

// Kinds of notification.
const (
	// KindFailure is a routine, hook or watcher that turned red.
	KindFailure = "failure"
	// KindApp is about the app itself (an update installed, or failed;
	// setup with steps left).
	KindApp = "app"
	// KindRun is a routine's or hook's own, asked for in its run (a plugin,
	// or a program through $PA_NOTIFY): it may carry a link (URL) or wait
	// for me to acknowledge it (Acknowledge).
	KindRun = "run"
	// kindAcknowledge is KindRun's name in earlier builds: read as KindRun.
	kindAcknowledge = "acknowledge"
)

// Sources: what made a notification.
const (
	// SourceSystem is the app's own (kinds failure and app): a routine,
	// hook or watcher that turned red; an update; setup.
	SourceSystem = "system"
	// SourceRun is what a routine or hook asked for in its run (kind run).
	SourceRun = "run"
)

// Keep is how many notifications are kept: the newest Count, none older
// than For, besides every one still waiting (settings
// notifications.max-kept and notifications.retention-days).
type Keep struct {
	Count int
	For   time.Duration
}

// DefaultKeep is what's kept when the settings can't be read: their
// defaults.
var DefaultKeep = Keep{Count: 200, For: 30 * 24 * time.Hour}

// File is the notifications file: written and read by the core only.
type File struct {
	SchemaVersion int            `json:"schemaVersion"`
	Notifications []Notification `json:"notifications"`
}

// Notification is one thing to tell me.
type Notification struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
	// Kind is "failure" (a routine, hook or watcher that turned red), "app"
	// (about the app, e.g. an update) or "run" (a routine's or hook's own,
	// asked for in its run: a plugin's, such as notify_me's, or a program's
	// through $PA_NOTIFY).
	Kind  string `json:"kind" jsonschema:"enum=failure,enum=app,enum=run"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	// Routine and Run (a run ID, as in `runs show`) are what it's about, if any.
	Routine string `json:"routine,omitempty"`
	Run     string `json:"run,omitempty"`
	// Hook is true when Routine names a hook, not a routine.
	Hook bool `json:"hook,omitempty"`
	// Watcher is the watcher it's about, if any.
	Watcher string `json:"watcher,omitempty"`
	// Update is true when it's about an update (one installed, or failed):
	// a click shows the app's updates.
	Update bool `json:"update,omitempty"`
	// Setup is true when it's about setup having steps left: a click shows
	// the app's setup.
	Setup bool `json:"setup,omitempty"`
	// Gaps is true when it's about a routine's or a hook's gaps (a
	// catch-up's end): a click shows its screen on its gaps.
	Gaps bool `json:"gaps,omitempty"`
	// URL is a link (http or https) a click on it opens (`notifications
	// open`: open-url); only kind run has one.
	URL string `json:"url,omitempty"`
	// Urgent breaks through focus modes where the OS allows (macOS
	// time-sensitive, Linux critical urgency).
	Urgent bool `json:"urgent,omitempty"`
	// DeliveredAt is when a frontend showed it; absent until then.
	DeliveredAt *time.Time `json:"deliveredAt,omitempty"`
	// Acknowledge is true when it waits for me to acknowledge it (only kind
	// run may): frontends show it with an Acknowledge action that runs
	// `notifications ack <id>`, and health is attention (unless something
	// makes it error) until then.
	Acknowledge bool `json:"acknowledge,omitempty"`
	// AcknowledgedAt is when I acknowledged it; absent while it waits.
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
}

// Waiting is whether it waits for me to acknowledge it.
func (n Notification) Waiting() bool { return n.Acknowledge && n.AcknowledgedAt == nil }

// Source is what made it: SourceRun for a routine's or hook's own (kind
// run), else SourceSystem (the app's own).
func (n Notification) Source() string {
	if n.Kind == KindRun {
		return SourceRun
	}
	return SourceSystem
}

// ListedNotification is a notification as `notifications list` gives it: with its
// source and whether it waits, so frontends needn't work them out.
type ListedNotification struct {
	Notification
	// Source is "system" (the app's own: a routine, hook or watcher that
	// turned red; an update; setup) or "run" (what a routine or hook asked
	// for in its run).
	Source string `json:"source" jsonschema:"enum=system,enum=run"`
	// Waiting is true while it waits for me to acknowledge it.
	Waiting bool `json:"waiting"`
	// Remote is the remote that made it ("": this core's own).
	Remote string `json:"remote,omitempty"`
}

// Filter is which notifications to list (zero: all of them).
type Filter struct {
	// Waiting: only those waiting for me to acknowledge them; Acknowledged:
	// only those I've acknowledged.
	Waiting, Acknowledged bool
	// Source: only those of this source ("": any).
	Source string
	// Pending: only those not delivered yet, in the order to deliver them
	// (oldest first).
	Pending bool
	// Before: only those after this one in the order listed (the next page).
	Before string
}

// List is the notifications f matches, in the one order (Sorted; pending
// ones oldest first), at most limit of them (0: all).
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

// Has is whether f has the notification with this ID.
func (f *File) Has(id string) bool {
	return slices.ContainsFunc(f.Notifications, func(n Notification) bool { return n.ID == id })
}

// WindowSize is how many of the newest, and of the oldest waiting, a Window has.
const WindowSize = 50

// Window is a bounded part of a core's notifications: the newest WindowSize,
// the oldest WindowSize waiting, and how many there are, and waiting.
type Window struct {
	Notifications []Notification `json:"notifications"`
	Count         int            `json:"count"`
	Waiting       int            `json:"waiting"`
}

// Window is f's Window.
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

// Sorted is the notifications in the one order they're listed in: those
// waiting for me to acknowledge them first, then the rest, each newest
// first.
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

// Add records a notification (its ID and time are set here), pruning what
// keep doesn't keep, and returns it. Only one of kind run may wait to be
// acknowledged or carry a link, and it must be Valid.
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

// DropSetup removes the setup notifications.
func DropSetup(path string) error {
	return update(path, func(f *File) { f.Notifications = slices.DeleteFunc(f.Notifications, IsSetup) })
}

// IsSetup is whether it's about setup having steps left: this core's own, never another's to show.
func IsSetup(n Notification) bool { return n.Setup }

// Prune drops what keep doesn't keep (lowering the settings takes effect
// without waiting for a new notification). Nothing to drop, it writes
// nothing.
func Prune(path string, keep Keep, now time.Time) error {
	f, err := Load(path)
	if err != nil || len(prune(slices.Clone(f.Notifications), keep, now)) == len(f.Notifications) {
		return err
	}
	return update(path, func(f *File) { f.Notifications = prune(f.Notifications, keep, now) })
}

// Valid says what's wrong with a notification a run asks for, if anything:
// it needs a title, a body when it's to be acknowledged (it says what to act
// on), and a link, if any, that's http or https.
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

// prune keeps the newest keep.Count notifications, none older than
// keep.For, besides every one still waiting.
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

// Waiting are the notifications waiting for me to acknowledge them, oldest
// first.
func (f *File) Waiting() []Notification {
	out := []Notification{}
	for _, n := range f.Notifications {
		if n.Waiting() {
			out = append(out, n)
		}
	}
	return out
}

// Acknowledge acknowledges the notifications named (all: every one
// waiting) and returns those it acknowledged. Naming one that isn't
// waiting (acknowledged already, or one that never waits) acknowledges
// nothing more; naming one that doesn't exist is an error, and nothing is
// acknowledged.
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

// MarkDelivered records that a frontend showed these notifications.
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

// Load reads the file; a missing one is empty.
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
	// Older versions also kept another kind ("routine"): it's dropped,
	// and gone from the file at the next write.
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

// Get finds one notification by ID.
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

// update applies fn under a cross-process lock and writes the file atomically.
func update(path string, fn func(*File)) error {
	return atomicfile.UpdateJSON(path, Load, func(f *File) error {
		fn(f)
		f.SchemaVersion = SchemaVersion
		return nil
	})
}
