package trust

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

type Surface struct {
	Servers      []string  `json:"servers"`
	Tools        []string  `json:"tools"`
	BuiltinTools []string  `json:"builtinTools,omitempty"`
	Folder       string    `json:"folder,omitempty"`
	Fixed        llm.Fixed `json:"fixed,omitempty"`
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
	if len(s.Fixed) == 0 {
		s.Fixed = nil
	}
	return s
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
	was := maps.Collect(old.Fixed.Each)
	for argument, value := range s.Fixed.Each {
		switch before, fixed := was[argument]; {
		case !fixed:
			out = append(out, fmt.Sprintf("fixes %s to %s now", argument, value))
		case before != value:
			out = append(out, fmt.Sprintf("fixes %s to %s, not %s", argument, value, before))
		}
	}
	now := maps.Collect(s.Fixed.Each)
	for argument, value := range old.Fixed.Each {
		if _, fixed := now[argument]; !fixed {
			out = append(out, fmt.Sprintf("no longer fixes %s to %s: the model chooses it", argument, value))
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
func (Plugin) noun() string      { return "a plugin" }
func (Dataset) noun() string     { return "a dataset" }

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

type Plugin struct {
	Description string            `json:"description"`
	ItsPlugin   string            `json:"itsPlugin,omitempty"`
	Files       map[string]string `json:"files,omitempty"`
	Secrets     []string          `json:"secrets,omitempty"`
}

func (p Plugin) changes(was part) []string {
	old, _ := was.(Plugin)
	var out []string
	for _, name := range slices.Sorted(maps.Keys(p.Files)) {
		switch sum, ran := old.Files[name]; {
		case !ran:
			out = append(out, "runs "+name+" now")
		case sum != p.Files[name]:
			out = append(out, "has another "+name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(old.Files)) {
		if _, runs := p.Files[name]; !runs {
			out = append(out, "no longer runs "+name)
		}
	}
	out = append(out, secretChanges(p.Secrets, old.Secrets)...)
	if len(out) == 0 && p.ItsPlugin != old.ItsPlugin {
		out = append(out, "is an account of a plugin that changed")
	}
	if len(out) == 0 && p.Description != old.Description {
		out = append(out, describedAnew)
	}
	return out
}

type Dataset struct {
	Version     int               `json:"version"`
	Kinds       map[string]string `json:"kinds"`
	Migrate     string            `json:"migrate,omitempty"`
	Description string            `json:"description"`
}

func (d Dataset) changes(was part) []string {
	old, _ := was.(Dataset)
	var out []string
	if d.Version != old.Version {
		out = append(out, fmt.Sprintf("is version %d now, not %d", d.Version, old.Version))
	}
	for _, kind := range slices.Sorted(maps.Keys(d.Kinds)) {
		switch sum, kept := old.Kinds[kind]; {
		case !kept:
			out = append(out, "keeps "+kind+" now")
		case sum != d.Kinds[kind]:
			out = append(out, "has other rules for "+kind)
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(old.Kinds)) {
		if _, keeps := d.Kinds[kind]; !keeps {
			out = append(out, "no longer keeps "+kind)
		}
	}
	switch {
	case d.Migrate == old.Migrate:
	case d.Migrate == "":
		out = append(out, "no longer has a migrate script")
	case old.Migrate == "":
		out = append(out, "runs a migrate script now")
	default:
		out = append(out, "has another migrate script")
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
	Plugin      *Plugin      `json:"plugin,omitempty"`
	Dataset     *Dataset     `json:"dataset,omitempty"`
}

func (a Approval) Secrets() []string {
	switch {
	case a.Program != nil:
		return a.Program.Secrets
	case a.Stream != nil:
		return a.Stream.Secrets
	}
	return nil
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
	case a.Plugin != nil:
		return *a.Plugin
	case a.Dataset != nil:
		return *a.Dataset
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
	return reflect.DeepEqual(a, o)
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
	out = append(out, secretChanges(p.Secrets, old.Secrets)...)
	if len(out) == 0 && p.Description != old.Description {
		out = append(out, describedAnew)
	}
	return out
}

func secretChanges(now, was []string) []string {
	var out []string
	for _, s := range now {
		if !slices.Contains(was, s) {
			out = append(out, "adds secret "+s)
		}
	}
	for _, s := range was {
		if !slices.Contains(now, s) {
			out = append(out, "drops secret "+s)
		}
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
