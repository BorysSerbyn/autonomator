package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func checkOn(o hooks.On, file string) error {
	switch {
	case o.Stream == "":
		return fmt.Errorf("%s: on.stream is required: the stream whose events it acts on", file)
	case !names.Valid(o.Stream):
		return fmt.Errorf("%s: on.stream %q isn't a stream's name", file, o.Stream)
	case o.Type != "" && !streams.ValidType(o.Type):
		return fmt.Errorf("%s: on.type %q: letters, digits and . _ : / -, like meeting.started", file, o.Type)
	}
	return nil
}

var TriggerFields = []programs.Field{
	{Name: "schedule", Type: "cron", Description: "When it runs (local time). Left out, with no on either, it runs only by hand."},
	{Name: "on", Type: "stream, type", Description: "Instead of a schedule: what it listens for: on.stream, a stream's name, and on.type, one of the event types that stream declares (left out, every type)."},
	{Name: "staleness", Type: "duration", Description: "How late a run may still start: after its scheduled time (default 1h), or after its event (default 10m)."},
	{Name: "rate", Type: "int", Description: "On events: at most this many runs an hour (default 60); far past it, it's paused."},
	{Name: "batch", Type: "bool", Description: "On events, a prompt only: true gives one run every event that came while it waited for its turn ({{events}}), instead of one run per event."},
	{Name: "expect", Type: "schedule, grace", Description: "On events: when its events should come. expect.schedule (cron, local time) opens a window at each of its times, and expect.grace says how long each stays open; one that closes with no event heard gives it a missed event. Part of what's trusted."},
	{Name: "timeout", Type: "duration", Description: "How long a run may take before it's stopped (default 20m)."},
	programs.EachRunField, programs.CatchUpWindowField,
}

type file struct {
	fileKeys      `yaml:",inline"`
	programs.Keys `yaml:",inline"`
	Writes        *bool         `yaml:"writes"`
	Schedule      *string       `yaml:"schedule"`
	On            *hooks.On     `yaml:"on"`
	Expect        *hooks.Expect `yaml:"expect"`
	Batch         *bool         `yaml:"batch"`
	Staleness     *string       `yaml:"staleness"`
	Timeout       *string       `yaml:"timeout"`
	EachRun       *string       `yaml:"each-run"`
	CatchUp       *string       `yaml:"catch-up-window"`
	Rate          *int          `yaml:"rate"`
}

func Parse(name, path, source string) (hooks.Definition, error) {
	h, err := parse(name, path, source)
	h.Stored = storedAs(h)
	return h, err
}

func parse(name, path, source string) (hooks.Definition, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case prompts.Ext:
		return parsePrompt(name, path, source)
	case ".yaml", ".yml":
	default:
		return hooks.Definition{}, fmt.Errorf("can't tell what %s is: give a .prompt file or a program's .yaml file", path)
	}
	base := filepath.Base(path)
	var f file
	desc, err := described{what: "an " + edge.Noun, name: name, path: path, source: source}.read(&f, &f.fileKeys)
	if err != nil {
		return hooks.Definition{}, err
	}
	if f.Batch != nil {
		return hooks.Definition{}, fmt.Errorf("%s: batch is for a prompt: a program gets one event per run", base)
	}
	vals := map[string]any{}
	for k, v := range map[string]*string{"schedule": f.Schedule, "staleness": f.Staleness, "timeout": f.Timeout, "each-run": f.EachRun, "catch-up-window": f.CatchUp} {
		if v != nil {
			vals[k] = *v
		}
	}
	if f.Rate != nil {
		vals["rate"] = *f.Rate
	}
	r := hooks.Definition{File: desc, On: f.On, Expect: f.Expect, Values: vals}
	if err := checkTrigger(r, base, ""); err != nil {
		return hooks.Definition{}, err
	}
	p, err := programs.Build(base, f.Keys, f.Writes)
	if err != nil {
		return hooks.Definition{}, err
	}
	r.Program = &p
	return r, programs.CheckValues(base, r.SettingsAt(""))
}

func checkTrigger(r hooks.Definition, file, prefix string) error {
	has := func(k string) bool { _, ok := r.Values[k]; return ok }
	switch {
	case r.On != nil && has("schedule"):
		return fmt.Errorf("%s: %sschedule and %son: it runs on a schedule or on a stream's events, not both", file, prefix, prefix)
	case r.On == nil && has("rate"):
		return fmt.Errorf("%s: %srate is for a "+edge.EventNoun+" (one on events: %son)", file, prefix, prefix)
	case r.On == nil && r.Batch:
		return fmt.Errorf("%s: %sbatch is for a "+edge.EventNoun+" (one on events: %son)", file, prefix, prefix)
	case r.On == nil && has("staleness") && !has("schedule"):
		return fmt.Errorf("%s: %sstaleness needs %sschedule (or %son)", file, prefix, prefix, prefix)
	case r.On == nil && r.Expect != nil:
		return fmt.Errorf("%s: %sexpect is for a "+edge.EventNoun+" (one on events: %son)", file, prefix, prefix)
	case r.On == nil:
		return nil
	}
	if err := checkOn(*r.On, file); err != nil || r.Expect == nil {
		return err
	}
	return checkExpect(*r.Expect, file, prefix)
}

func checkExpect(e hooks.Expect, file, prefix string) error {
	key := prefix + "expect."
	if e.Schedule == "" || e.Grace == "" {
		return fmt.Errorf("%s: %sexpect needs schedule (cron: a window opens at each of its times) and grace (a duration: how long each stays open)", file, prefix)
	}
	if _, err := (settings.Setting{Key: key + "schedule", Type: settings.TypeCron}).Parse(e.Schedule); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if _, err := (settings.Setting{Key: key + "grace", Type: settings.TypeDuration}).Parse(e.Grace); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func parsePrompt(name, path, source string) (hooks.Definition, error) {
	p, err := prompts.Parse(path, name, source)
	if err != nil {
		return hooks.Definition{}, err
	}
	r := hooks.Definition{File: p.File, Prompt: &p.Prompt, Values: p.Values}
	if raw, ok := p.Values["on"]; ok {
		on, err := onOf(raw)
		if err != nil {
			return hooks.Definition{}, err
		}
		r.On = &on
	}
	if raw, ok := p.Values["expect"]; ok {
		e, err := expectOf(raw)
		if err != nil {
			return hooks.Definition{}, err
		}
		r.Expect = &e
	}
	if v, ok := p.Values["batch"]; ok {
		b, ok := v.(bool)
		if !ok {
			return hooks.Definition{}, fmt.Errorf("%s.batch: want true or false", prompts.Namespace)
		}
		r.Batch = b
	}
	if err := checkTrigger(r, prompts.Namespace, prompts.Namespace+"."); err != nil {
		return hooks.Definition{}, errors.New(strings.TrimPrefix(err.Error(), prompts.Namespace+": "))
	}
	if r.On != nil && len(p.Params) > 0 {
		return hooks.Definition{}, fmt.Errorf("%s.parameters: a "+edge.EventNoun+" (on events) has none: it gets its event", prompts.Namespace)
	}
	return r, programs.CheckValues(path, r.SettingsAt(""))
}

func onOf(raw any) (hooks.On, error) {
	var on hooks.On
	m, ok := raw.(map[string]any)
	if !ok {
		return on, fmt.Errorf("%s.on: want {stream: <stream>, type: <event type>}", prompts.Namespace)
	}
	for k, v := range m {
		s, ok := v.(string)
		switch {
		case !ok:
			return on, fmt.Errorf("%s.on.%s: want text", prompts.Namespace, k)
		case k == "stream":
			on.Stream = s
		case k == "type":
			on.Type = s
		default:
			return on, fmt.Errorf("%s.on: unknown field %q (stream, type)", prompts.Namespace, k)
		}
	}
	return on, nil
}

func expectOf(raw any) (hooks.Expect, error) {
	var e hooks.Expect
	m, ok := raw.(map[string]any)
	if !ok {
		return e, fmt.Errorf("%s.expect: want {schedule: <cron>, grace: <duration>}", prompts.Namespace)
	}
	for k, v := range m {
		s, ok := v.(string)
		switch {
		case !ok:
			return e, fmt.Errorf("%s.expect.%s: want text", prompts.Namespace, k)
		case k == "schedule":
			e.Schedule = s
		case k == "grace":
			e.Grace = s
		default:
			return e, fmt.Errorf("%s.expect: unknown field %q (schedule, grace)", prompts.Namespace, k)
		}
	}
	return e, nil
}

var (
	Scheduled = hooks.Stored{Section: "routines", Data: "program-data", Secret: "program"}
	OnEvents  = hooks.Stored{Section: "hooks", Data: "hook-data", Secret: "hook"}
)

func storedAs(h hooks.Definition) hooks.Stored {
	if h.On != nil {
		return OnEvents
	}
	return Scheduled
}

type Automations struct{ Dir string }

const ProgramFile = "automation.yaml"

var ProgramFiles = []string{ProgramFile, "routine.yaml", "hook.yaml", "program.yaml"}

func ProgramFileIn(dir string) string {
	for _, f := range ProgramFiles {
		if p := filepath.Join(dir, f); exists(p) {
			return p
		}
	}
	return filepath.Join(dir, ProgramFile)
}

func (s Automations) Prompts() string { return filepath.Join(s.Dir, "prompts") }

func (s Automations) Programs() string { return filepath.Join(s.Dir, "programs") }

func (s Automations) promptPath(name string) string {
	return filepath.Join(s.Prompts(), name+prompts.Ext)
}

func (s Automations) programs() programs.Folder[hooks.Definition] {
	return programs.Folder[hooks.Definition]{Dir: s.Programs(), Noun: edge.Noun, Create: "create", Read: s.readProgram, File: ProgramFileIn,
		Check: func(name, from string, raw []byte) (string, []string, error) {
			h, err := Parse(name, from, string(raw))
			if err == nil {
				err = hooks.RequireOutcome(h)
			}
			if err != nil {
				return "", nil, err
			}
			return ProgramFile, []string{programs.Beside(from, h.Program.Executable)}, nil
		}}
}

func (s Automations) Path(name string) string {
	if p := s.promptPath(name); exists(p) {
		return p
	}
	return ProgramFileIn(filepath.Join(s.Programs(), name))
}

func (s Automations) taken(name string) bool {
	return names.Valid(name) && (exists(s.promptPath(name)) || s.programs().Exists(name))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s Automations) Load() (hooks.Folder, error) {
	partials, err := prompts.Load(s.Prompts())
	if err != nil {
		return hooks.Folder{}, err
	}
	set, err := s.programs().Load()
	if err != nil {
		return hooks.Folder{}, err
	}
	out := hooks.Folder{Hooks: set.Items, Broken: set.Broken, Partials: partials}
	entries, err := os.ReadDir(s.Prompts())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return hooks.Folder{}, err
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), prompts.Ext)
		if e.IsDir() || !ok || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(s.Prompts(), e.Name())
		h, err := s.readPrompt(name)
		if err == nil && s.programs().Exists(name) {
			err = fmt.Errorf("it's both %s and %s: delete one (neither runs until then)", path, filepath.Join(s.Programs(), name))
		}
		if err != nil {
			out.Broken = append(out.Broken, installation.Broken{Name: name, Path: path, Err: err})
			continue
		}
		out.Hooks = append(out.Hooks, h)
	}
	return out, nil
}

func (s Automations) readPrompt(name string) (hooks.Definition, error) {
	path := s.promptPath(name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return hooks.Definition{}, err
	}
	return Parse(name, path, string(raw))
}

func (s Automations) readProgram(dir string) (hooks.Definition, error) {
	name, path := filepath.Base(dir), ProgramFileIn(dir)
	raw, err := os.ReadFile(path)
	if err != nil {
		return hooks.Definition{}, err
	}
	h, err := Parse(name, path, string(raw))
	if err != nil {
		return hooks.Definition{}, err
	}
	if h.Program == nil {
		return hooks.Definition{}, fmt.Errorf("%s holds a prompt: a prompt is a file of its own (%s)", path, s.promptPath(name))
	}
	p, err := programs.Locate(*h.Program, dir)
	if err != nil {
		return hooks.Definition{}, err
	}
	h.Program = &p
	return h, nil
}

func (s Automations) Write(name, from string, raw []byte, replace bool) (hooks.Definition, error) {
	if !names.Valid(name) {
		return hooks.Definition{}, fmt.Errorf("%q can't name an %s: lowercase letters, digits and dashes", name, edge.Noun)
	}
	h, err := Parse(name, from, string(raw))
	if err == nil {
		err = hooks.RequireOutcome(h)
	}
	if err != nil {
		return hooks.Definition{}, err
	}
	switch exists := s.taken(name); {
	case exists && !replace:
		return hooks.Definition{}, fmt.Errorf("%s %q already exists (%s); update it instead", edge.Noun, name, s.Path(name))
	case !exists && replace:
		return hooks.Definition{}, fmt.Errorf("no %s %q to update; add it instead", edge.Noun, name)
	}
	if h.Program != nil {
		out, err := s.programs().Write(name, from, raw, s.programs().Exists(name))
		if err == nil {
			_ = os.Remove(s.promptPath(name))
		}
		return out, err
	}
	if err := os.MkdirAll(s.Prompts(), 0o700); err != nil {
		return hooks.Definition{}, err
	}
	if err := atomicfile.Write(s.promptPath(name), raw); err != nil {
		return hooks.Definition{}, err
	}
	if s.programs().Exists(name) {
		if _, err := s.programs().Delete(name); err != nil {
			return hooks.Definition{}, err
		}
	}
	return s.readPrompt(name)
}

func (s Automations) Delete(name string) (string, error) {
	if p := s.promptPath(name); names.Valid(name) && exists(p) {
		return p, os.Remove(p)
	}
	return s.programs().Delete(name)
}

func (s Automations) Add(name, from string, replace bool) (hooks.Definition, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return hooks.Definition{}, err
	}
	return s.Write(name, from, raw, replace)
}
