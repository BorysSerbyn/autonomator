package trust

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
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
	Executable  string   `json:"executable"`
	Description string   `json:"description"`
	Writes      bool     `json:"writes"`
	Secrets     []string `json:"secrets,omitempty"`
}

type Stream struct {
	Program
	Events map[string]string `json:"events,omitempty"`
}

type part interface {
	noun() string
	changes(old part) []string
}

func (Surface) noun() string     { return "a prompt" }
func (Program) noun() string     { return "a program" }
func (Stream) noun() string      { return "a stream" }
func (ExternalApp) noun() string { return "an app" }

func (s Surface) changes(old part) []string {
	was, _ := old.(Surface)
	return s.Changes(was)
}

func (s Stream) changes(old part) []string {
	was, _ := old.(Stream)
	out := append(s.changesFrom(was.Program), eventChanges(s.Events, was.Events)...)
	if len(out) > 1 && out[0] == describedAnew {
		out = out[1:]
	}
	return out
}

type ExternalApp struct {
	Running     string `json:"running"`
	Start       string `json:"start"`
	Stop        string `json:"stop"`
	Description string `json:"description"`
}

func (d ExternalApp) changes(was part) []string {
	old, _ := was.(ExternalApp)
	var out []string
	if d.Running != old.Running {
		out = append(out, "has another running script")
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
	Stream string              `json:"stream"`
	Type   string              `json:"type,omitempty"`
	Batch  bool                `json:"batch,omitempty"`
	Expect *automations.Expect `json:"expect,omitempty"`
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
	switch {
	case old.Expect == nil && t.Expect != nil:
		out = append(out, "expects its events at times")
	case t.Expect == nil && old.Expect != nil:
		out = append(out, "no longer expects its events at times")
	case t.Expect != nil && *t.Expect != *old.Expect:
		out = append(out, "expects its events at other times")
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
	Stream      *Stream      `json:"stream,omitempty"`
	ExternalApp *ExternalApp `json:"externalApp,omitempty"`
}

func (a Approval) action() part {
	switch {
	case a.Surface != nil:
		return *a.Surface
	case a.Program != nil:
		return *a.Program
	case a.Stream != nil:
		return *a.Stream
	case a.ExternalApp != nil:
		return *a.ExternalApp
	}
	return nil
}

func (a Approval) Normalized() Approval {
	if a.Surface != nil {
		s := a.Surface.Normalized()
		a.Surface = &s
	}
	if a.Program != nil {
		p := a.Program.normalized()
		a.Program = &p
	}
	if a.Stream != nil {
		w := *a.Stream
		w.Program = w.normalized()
		if len(w.Events) == 0 {
			w.Events = nil
		}
		a.Stream = &w
	}
	return a
}

func (a Approval) Equal(o Approval) bool {
	a, o = a.Normalized(), o.Normalized()
	if a.Surface != nil && o.Surface != nil {
		if !samePlugins(a.Surface.Plugins, o.Surface.Plugins) {
			return false
		}
		x, y := *a.Surface, *o.Surface
		x.Plugins, y.Plugins = nil, nil
		a.Surface, o.Surface = &x, &y
	}
	return reflect.DeepEqual(a, o)
}

func samePlugins(x, y map[string]any) bool {
	if len(x) == 0 || len(y) == 0 {
		return len(x) == len(y)
	}
	a, _ := json.Marshal(x)
	b, _ := json.Marshal(y)
	return string(a) == string(b)
}

func (a Approval) Changes(old Approval) []string {
	a, old = a.Normalized(), old.Normalized()
	var trig []string
	switch {
	case a.Trigger != nil && old.Trigger != nil:
		trig = a.Trigger.changes(*old.Trigger)
	case a.Trigger != nil:
		trig = []string{"runs on events now"}
	case old.Trigger != nil:
		trig = []string{"no longer runs on events"}
	}
	return append(a.actionChanges(old), trig...)
}

const describedAnew = "changes its description file"

func (a Approval) actionChanges(old Approval) []string {
	now, was := a.action(), old.action()
	switch {
	case now == nil:
		return nil
	case was != nil && now.noun() != was.noun():
		return []string{"is " + now.noun() + " now, not " + was.noun()}
	}
	return now.changes(was)
}

func (p Program) normalized() Program {
	p.Secrets = slices.Clone(p.Secrets)
	sort.Strings(p.Secrets)
	if len(p.Secrets) == 0 {
		p.Secrets = nil
	}
	return p
}

func (p Program) changes(old part) []string {
	was, _ := old.(Program)
	return p.changesFrom(was)
}

func (p Program) changesFrom(old Program) []string {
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
