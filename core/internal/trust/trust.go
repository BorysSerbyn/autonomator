package trust

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
	"sort"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/former"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

type Surface struct {
	Servers      []string       `json:"servers"`
	Tools        []string       `json:"tools"`
	BuiltinTools []string       `json:"builtinTools,omitempty"`
	Folder       string         `json:"folder,omitempty"`
	Plugins      map[string]any `json:"plugins,omitempty"`
}

func (s Surface) Normalized() Surface {
	sorted := func(l []string) []string {
		out := slices.Clone(l)
		sort.Strings(out)
		if out == nil {
			out = []string{}
		}
		return out
	}
	s.Servers, s.Tools, s.BuiltinTools = sorted(s.Servers), sorted(s.Tools), sorted(s.BuiltinTools)
	if len(s.BuiltinTools) == 0 {
		s.BuiltinTools = nil
	}
	if len(s.Plugins) == 0 {
		s.Plugins = nil
	}
	return s
}

func (s Surface) Equal(o Surface) bool {
	a, _ := json.Marshal(s.Normalized())
	b, _ := json.Marshal(o.Normalized())
	return string(a) == string(b)
}

func (s Surface) Changes(old Surface) []string {
	s, old = s.Normalized(), old.Normalized()
	var out []string
	list := func(what string, now, was []string) {
		for _, x := range now {
			if !slices.Contains(was, x) {
				out = append(out, fmt.Sprintf("adds %s %s", what, x))
			}
		}
		for _, x := range was {
			if !slices.Contains(now, x) {
				out = append(out, fmt.Sprintf("drops %s %s", what, x))
			}
		}
	}
	list("server", s.Servers, old.Servers)
	list("tool", s.Tools, old.Tools)
	list("built-in tool", s.BuiltinTools, old.BuiltinTools)
	if s.Folder != old.Folder {
		out = append(out, fmt.Sprintf("changes its folder from %q to %q", old.Folder, s.Folder))
	}
	names := map[string]bool{}
	for n := range s.Plugins {
		names[n] = true
	}
	for n := range old.Plugins {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		if !reflect.DeepEqual(s.Plugins[n], old.Plugins[n]) {
			out = append(out, fmt.Sprintf("changes its %s plugin settings", n))
		}
	}
	return out
}

type Program struct {
	Executable  string            `json:"executable"`
	Description string            `json:"description"`
	Writes      bool              `json:"writes"`
	Secrets     []string          `json:"secrets,omitempty"`
	Events      map[string]string `json:"events,omitempty"`
}

type ExternalApp struct {
	Process     string `json:"process"`
	Start       string `json:"start"`
	Stop        string `json:"stop"`
	Description string `json:"description"`
}

func (d ExternalApp) changes(old ExternalApp) []string {
	var out []string
	if d.Process != old.Process {
		out = append(out, fmt.Sprintf("changes its process from %s to %s", old.Process, d.Process))
	}
	if d.Start != old.Start {
		out = append(out, "has another start script")
	}
	if d.Stop != old.Stop {
		out = append(out, "has another stop script")
	}
	if len(out) == 0 && d.Description != old.Description {
		out = append(out, describedAnew)
	}
	return out
}

type Trigger struct {
	Stream  string `json:"stream"`
	Watcher string `json:"watcher" desc:"Watcher is Stream under its former name, for apps from before streams."`
	Type    string `json:"type,omitempty"`
	Batch   bool   `json:"batch,omitempty"`
}

func (t Trigger) MarshalJSON() ([]byte, error) {
	type plain Trigger
	t.Watcher = t.Stream
	return json.Marshal(plain(t))
}

func (t *Trigger) UnmarshalJSON(b []byte) error {
	type plain Trigger
	return former.Unmarshal(b, (*plain)(t))
}

func (t Trigger) changes(old Trigger) []string {
	var out []string
	if t.Stream != old.Stream {
		out = append(out, fmt.Sprintf("listens to the stream %s, not %s", t.Stream, old.Stream))
	}
	if t.Type != old.Type {
		if t.Type == "" {
			out = append(out, "acts on every type of event, not only "+old.Type)
		} else {
			out = append(out, "acts on "+t.Type+" events, not "+orEvery(old.Type))
		}
	}
	if t.Batch != old.Batch {
		if t.Batch {
			out = append(out, "takes events in batches")
		} else {
			out = append(out, "no longer takes events in batches")
		}
	}
	return out
}

func orEvery(t string) string {
	if t == "" {
		return "every type"
	}
	return t + " ones"
}

type Approval struct {
	Surface     *Surface     `json:"surface,omitempty"`
	Program     *Program     `json:"program,omitempty"`
	Trigger     *Trigger     `json:"trigger,omitempty"`
	Stream      *Program     `json:"stream,omitempty"`
	Watcher     *Program     `json:"watcher,omitempty" desc:"Watcher is Stream under its former name: written with it, so a\nversion from before streams still finds it trusted."`
	ExternalApp *ExternalApp `json:"externalApp,omitempty"`
	Consents    []string     `json:"consents" desc:"Consents are what it depends on that needs my consent: a permission, an app turned off."`
	Permissions []string     `json:"permissions,omitempty" desc:"Permissions and Holds are former records, read into Consents."`
	Holds       []string     `json:"holds,omitempty"`
}

func (a Approval) Normalized() Approval {
	a = a.current()
	if a.Surface != nil {
		s := a.Surface.Normalized()
		a.Surface = &s
	}
	if a.Program != nil {
		p := *a.Program
		p.Secrets = slices.Clone(p.Secrets)
		sort.Strings(p.Secrets)
		if len(p.Secrets) == 0 {
			p.Secrets = nil
		}
		a.Program = &p
	}
	if a.Stream != nil {
		w := *a.Stream
		w.Secrets = slices.Clone(w.Secrets)
		sort.Strings(w.Secrets)
		if len(w.Secrets) == 0 {
			w.Secrets = nil
		}
		a.Stream = &w
	}
	a.Consents = slices.Compact(slices.Sorted(slices.Values(a.Consents)))
	if a.Consents == nil {
		a.Consents = []string{}
	}
	return a
}

func (a Approval) current() Approval {
	if a.Stream == nil {
		a.Stream = a.Watcher
	}
	a.Watcher = nil
	return a
}

func (a Approval) Equal(o Approval) bool {
	x, _ := json.Marshal(a.Normalized())
	y, _ := json.Marshal(o.Normalized())
	return string(x) == string(y)
}

func (a Approval) Changes(old Approval) []string {
	a, old = a.Normalized(), old.Normalized()
	var trig []string
	switch {
	case a.Trigger != nil && old.Trigger != nil:
		trig = a.Trigger.changes(*old.Trigger)
	case a.Trigger != nil:
		trig = []string{"is a hook now, acting on events"}
	case old.Trigger != nil:
		trig = []string{"is no longer a hook"}
	}
	a.Trigger, old.Trigger = nil, nil
	consents := consentChanges(a.Consents, old.Consents)
	action := a.actionChanges(old)
	if len(consents) > 0 && slices.Equal(action, []string{describedAnew}) {
		action = nil
	}
	return append(append(consents, action...), trig...)
}

func consentChanges(now, was []string) []string {
	var out []string
	for _, c := range now {
		if !slices.Contains(was, c) {
			out = append(out, "needs "+c+" now")
		}
	}
	for _, c := range was {
		if !slices.Contains(now, c) {
			out = append(out, "no longer needs "+c)
		}
	}
	return out
}

const describedAnew = "changes its description file"

func (a Approval) actionChanges(old Approval) []string {
	switch {
	case a.ExternalApp != nil && old.ExternalApp != nil:
		return a.ExternalApp.changes(*old.ExternalApp)
	case a.Stream != nil && old.Stream != nil:
		return a.Stream.changes(*old.Stream)
	case a.Stream != nil || old.Stream != nil || a.ExternalApp != nil || old.ExternalApp != nil:
		return []string{"is something else now"}
	case a.Program != nil && old.Program == nil:
		return []string{"is a program now, not an LLM routine"}
	case a.Program == nil && old.Program != nil:
		return []string{"is an LLM routine now, not a program"}
	case a.Program != nil:
		return a.Program.changes(*old.Program)
	case a.Surface != nil && old.Surface != nil:
		return a.Surface.Changes(*old.Surface)
	case a.Surface != nil:
		return a.Surface.Changes(Surface{})
	}
	return nil
}

func (p Program) changes(old Program) []string {
	var out []string
	if p.Executable != old.Executable {
		out = append(out, "has another executable")
	}
	if p.Writes != old.Writes {
		if p.Writes {
			out = append(out, "now writes")
		} else {
			out = append(out, "no longer writes")
		}
	}
	for _, s := range p.Secrets {
		if !slices.Contains(old.Secrets, s) {
			out = append(out, "adds secret "+s)
		}
	}
	for _, s := range old.Secrets {
		if !slices.Contains(p.Secrets, s) {
			out = append(out, "drops secret "+s)
		}
	}
	out = append(out, eventChanges(p.Events, old.Events)...)
	if len(out) == 0 && p.Description != old.Description {
		out = append(out, describedAnew)
	}
	return out
}

func eventChanges(now, was map[string]string) []string {
	var out []string
	for _, t := range slices.Sorted(maps.Keys(now)) {
		switch label, ok := was[t]; {
		case !ok:
			out = append(out, fmt.Sprintf("declares %s events now (%s)", t, now[t]))
		case label != now[t]:
			out = append(out, fmt.Sprintf("calls %s %q, not %q", t, now[t], label))
		}
	}
	for _, t := range slices.Sorted(maps.Keys(was)) {
		if _, ok := now[t]; !ok {
			out = append(out, fmt.Sprintf("no longer declares %s events (%s)", t, was[t]))
		}
	}
	return out
}

type Record struct {
	Approval
	TrustedAt time.Time `json:"trustedAt"`
}

func (r Record) Unrecorded() bool { return r.Consents == nil }

func (r Record) Approves(cur Approval) bool {
	if r.Unrecorded() {
		cur.Consents = nil
	}
	return cur.Equal(r.Approval)
}

func (r Record) ChangesTo(cur Approval) []string {
	if r.Unrecorded() {
		cur.Consents = nil
	}
	return cur.Changes(r.Approval)
}

func (r Record) migrated() Record {
	if r.Consents == nil && (r.Permissions != nil || r.Holds != nil) {
		r.Consents = []string{}
		for _, p := range r.Permissions {
			r.Consents = append(r.Consents, "the "+p+" permission")
		}
		for _, h := range r.Holds {
			r.Consents = append(r.Consents, h+" turned off")
		}
	}
	r.Permissions, r.Holds = nil, nil
	return r
}

type File struct {
	SchemaVersion int               `json:"schemaVersion"`
	Routines      map[string]Record `json:"routines"`
}

type Store struct{ Path string }

func (st Store) Load() (f *File, ok bool, err error) {
	b, err := os.ReadFile(st.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return &File{SchemaVersion: 1, Routines: map[string]Record{}}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	f = &File{}
	if err := json.Unmarshal(b, f); err != nil {
		return nil, false, fmt.Errorf("%s: %w", st.Path, err)
	}
	if f.Routines == nil {
		f.Routines = map[string]Record{}
	}
	for name, r := range f.Routines {
		r.Approval = r.current()
		f.Routines[name] = r.migrated()
	}
	return f, true, nil
}

func (st Store) Trust(approvals map[string]Approval, now time.Time) error {
	return st.update(func(f *File) {
		for name, a := range approvals {
			f.Routines[name] = Record{Approval: a.Normalized(), TrustedAt: now}
		}
	})
}

func (st Store) RecordConsents(current map[string][]string) error {
	return st.update(func(f *File) {
		for name, consents := range current {
			if rec, ok := f.Routines[name]; ok && rec.Unrecorded() {
				rec.Consents = Approval{Consents: consents}.Normalized().Consents
				f.Routines[name] = rec
			}
		}
	})
}

func (st Store) Forget(name string) error {
	return st.update(func(f *File) { delete(f.Routines, name) })
}

func (st Store) Init(current map[string]Approval, now time.Time) error {
	return atomicfile.Locked(st.Path, func() error {
		f, ok, err := st.Load()
		if err != nil || ok {
			return err
		}
		for name, a := range current {
			f.Routines[name] = Record{Approval: a.Normalized(), TrustedAt: now}
		}
		return st.write(f)
	})
}

func (st Store) update(fn func(*File)) error {
	return atomicfile.Locked(st.Path, func() error {
		f, _, err := st.Load()
		if err != nil {
			return err
		}
		fn(f)
		return st.write(f)
	})
}

func (st Store) write(f *File) error {
	out := *f
	out.SchemaVersion = 1
	out.Routines = make(map[string]Record, len(f.Routines))
	for name, r := range f.Routines {
		r.Watcher = r.Stream
		out.Routines[name] = r
	}
	return atomicfile.WriteJSON(st.Path, out)
}
