package hooks

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type On struct {
	Stream string `yaml:"stream" json:"stream"`
	Type   string `yaml:"type,omitempty" json:"type,omitempty"`
	Label  string `yaml:"-" json:"label,omitempty" desc:"Label is what its type means, as its stream declares it (\"End key\npressed\"): set by the app from the stream, never written in its\nfile. Absent when it has no type, or its stream declares none."`
}

func (o On) Matches(t string) bool { return o.Type == "" || o.Type == t }

func (o On) String() string {
	switch {
	case o.Type == "":
		return "any event (from " + o.Stream + ")"
	case o.Label == "":
		return "a " + o.Type + " event (from " + o.Stream + ")"
	}
	return o.Label + " (from " + o.Stream + ")"
}

func (o On) When() string { return "When " + o.String() }

func (o On) check(file string) error {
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

type Hook struct {
	Name        string
	Dir, Path   string
	Description string
	On          *On
	Batch       bool
	Prompt      *prompts.Prompt
	Program     *programs.Program
	File        map[string]any
	Source      string
}

func (r Hook) Settings(prefix string) []settings.Setting {
	enabled := settings.ScheduleEnabled
	if r.On != nil {
		enabled = settings.EventEnabled
	}
	out := settings.FieldSettings(prefix, r.File, enabled, r.triggerFields(), settings.RunFields)
	if r.Prompt != nil {
		out = append(out, settings.FieldSettings(prefix, r.File, settings.PromptFields)...)
		for _, p := range r.Prompt.Params {
			out = append(out, p.Setting(prefix))
		}
	}
	return out
}

func (r Hook) triggerFields() []settings.Field {
	if r.On != nil {
		return settings.EventFields
	}
	return settings.ScheduleFields
}

var TriggerFields = []programs.Field{
	{Name: "schedule", Type: "cron", Description: "When it runs (local time). Left out, with no on either, it runs only by hand."},
	{Name: "on", Type: "stream, type", Description: "Instead of a schedule: what it listens for: on.stream, a stream's name, and on.type, one of the event types that stream declares (left out, every type)."},
	{Name: "staleness", Type: "duration", Description: "How late a run may still start: after its scheduled time (default 1h), or after its event (default 10m)."},
	{Name: "rate", Type: "int", Description: "On events: at most this many runs an hour (default 60); far past it, it's paused."},
	{Name: "batch", Type: "bool", Description: "On events, a prompt only: true gives one run every event that came while it waited for its turn ({{events}}), instead of one run per event."},
	{Name: "timeout", Type: "duration", Description: "How long a run may take before it's stopped (default 20m)."},
	programs.EachRunField, programs.CatchUpWindowField,
}

type file struct {
	programs.File `yaml:",inline"`
	Writes        *bool   `yaml:"writes"`
	Schedule      *string `yaml:"schedule"`
	On            *On     `yaml:"on"`
	Batch         *bool   `yaml:"batch"`
	Staleness     *string `yaml:"staleness"`
	Timeout       *string `yaml:"timeout"`
	EachRun       *string `yaml:"each-run"`
	CatchUp       *string `yaml:"catch-up-window"`
	Rate          *int    `yaml:"rate"`
}

func Parse(name, path, source string) (Hook, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case prompts.Ext:
		return parsePrompt(name, path, source)
	case ".yaml", ".yml":
	default:
		return Hook{}, fmt.Errorf("can't tell what %s is: give a .prompt file or a program's .yaml file", path)
	}
	base := filepath.Base(path)
	if err := programs.CheckName("an "+vocabulary.Noun, name, source); err != nil {
		return Hook{}, err
	}
	var f file
	if err := yamlfile.DecodeStrict([]byte(source), &f); err != nil {
		return Hook{}, fmt.Errorf("%s: %w", base, err)
	}
	if f.Batch != nil {
		return Hook{}, fmt.Errorf("%s: batch is for a prompt: a program gets one event per run", base)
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
	r := Hook{Name: name, Description: f.Description, On: f.On, File: vals, Source: source}
	if err := r.checkTrigger(base, ""); err != nil {
		return Hook{}, err
	}
	p, err := programs.Build(name, base, f.File, f.Writes, source)
	if err != nil {
		return Hook{}, err
	}
	r.Program = &p
	return r, programs.CheckValues(base, r.Settings(""))
}

func (r Hook) checkTrigger(file, prefix string) error {
	has := func(k string) bool { _, ok := r.File[k]; return ok }
	switch {
	case r.On != nil && has("schedule"):
		return fmt.Errorf("%s: %sschedule and %son: it runs on a schedule or on a stream's events, not both", file, prefix, prefix)
	case r.On == nil && has("rate"):
		return fmt.Errorf("%s: %srate is for a "+vocabulary.EventNoun+" (one on events: %son)", file, prefix, prefix)
	case r.On == nil && r.Batch:
		return fmt.Errorf("%s: %sbatch is for a "+vocabulary.EventNoun+" (one on events: %son)", file, prefix, prefix)
	case r.On == nil && has("staleness") && !has("schedule"):
		return fmt.Errorf("%s: %sstaleness needs %sschedule (or %son)", file, prefix, prefix, prefix)
	case r.On != nil:
		return r.On.check(file)
	}
	return nil
}

func parsePrompt(name, path, source string) (Hook, error) {
	p, err := prompts.Parse(path, name, source)
	if err != nil {
		return Hook{}, err
	}
	r := Hook{Name: name, Description: p.Description, Prompt: &p, File: p.File, Source: source}
	if raw, ok := p.File["on"]; ok {
		on, err := onOf(raw)
		if err != nil {
			return Hook{}, err
		}
		r.On = &on
	}
	if v, ok := p.File["batch"]; ok {
		b, ok := v.(bool)
		if !ok {
			return Hook{}, fmt.Errorf("%s.batch: want true or false", prompts.Namespace)
		}
		r.Batch = b
	}
	if err := r.checkTrigger(prompts.Namespace, prompts.Namespace+"."); err != nil {
		return Hook{}, errors.New(strings.TrimPrefix(err.Error(), prompts.Namespace+": "))
	}
	if r.On != nil && len(p.Params) > 0 {
		return Hook{}, fmt.Errorf("%s.parameters: a "+vocabulary.EventNoun+" (on events) has none: it gets its event", prompts.Namespace)
	}
	return r, programs.CheckValues(path, r.Settings(""))
}

func onOf(raw any) (On, error) {
	var on On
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

type Store struct {
	Dir, Noun string
	OnEvents  bool
}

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

func (s Store) Prompts() string  { return filepath.Join(s.Dir, "prompts") }
func (s Store) Programs() string { return filepath.Join(s.Dir, "programs") }

func (s Store) promptPath(name string) string { return filepath.Join(s.Prompts(), name+prompts.Ext) }

func (s Store) programs() programs.Folder[Hook] {
	return programs.Folder[Hook]{Dir: s.Programs(), Noun: s.Noun, Create: "create", Read: s.readProgram, File: ProgramFileIn,
		Check: func(name, from string, raw []byte) (string, []string, error) {
			h, err := Parse(name, from, string(raw))
			if err == nil {
				err = RequireOutcome(h)
			}
			if err != nil {
				return "", nil, err
			}
			return ProgramFile, []string{programs.ExecutableBeside(from, h.Source)}, nil
		}}
}

func (s Store) Path(name string) string {
	if p := s.promptPath(name); exists(p) {
		return p
	}
	return ProgramFileIn(filepath.Join(s.Programs(), name))
}

func (s Store) taken(name string) bool {
	return names.Valid(name) && (exists(s.promptPath(name)) || s.programs().Exists(name))
}

func (s Store) Exists(name string) bool {
	if !s.taken(name) {
		return false
	}
	path := s.Path(name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return !s.OnEvents
	}
	h, err := Parse(name, path, string(raw))
	if err != nil {
		return !s.OnEvents
	}
	return s.mine(h)
}

func (s Store) mine(h Hook) bool { return (h.On != nil) == s.OnEvents }

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s Store) Load() (*programs.Set[Hook], error) {
	set, err := s.programs().Load()
	if err != nil {
		return nil, err
	}
	set.Items = slices.DeleteFunc(set.Items, func(h Hook) bool { return !s.mine(h) })
	if s.OnEvents {
		set.Errors = nil
	}
	entries, err := os.ReadDir(s.Prompts())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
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
		switch {
		case err != nil && !s.OnEvents:
			set.Errors = append(set.Errors, &programs.FileError{Name: name, Path: path, Err: err})
		case err == nil && s.mine(h):
			set.Items = append(set.Items, h)
		}
	}
	return set, nil
}

func (s Store) readPrompt(name string) (Hook, error) {
	path := s.promptPath(name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Hook{}, err
	}
	h, err := Parse(name, path, string(raw))
	if err != nil {
		return Hook{}, err
	}
	h.Dir, h.Path, h.Prompt.Path = s.Prompts(), path, path
	return h, nil
}

func (s Store) readProgram(dir string) (Hook, error) {
	name, path := filepath.Base(dir), ProgramFileIn(dir)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Hook{}, err
	}
	h, err := Parse(name, path, string(raw))
	if err != nil {
		return Hook{}, err
	}
	if h.Program == nil {
		return Hook{}, fmt.Errorf("%s holds a prompt: a prompt is a file of its own (%s)", path, s.promptPath(name))
	}
	p, err := programs.Locate(*h.Program, dir, filepath.Base(path))
	if err != nil {
		return Hook{}, err
	}
	h.Dir, h.Path, h.Program = dir, path, &p
	return h, nil
}

func (s Store) Write(name, from string, raw []byte, replace bool) (Hook, error) {
	if !names.Valid(name) {
		return Hook{}, fmt.Errorf("%q can't name a %s: lowercase letters, digits and dashes", name, s.Noun)
	}
	h, err := Parse(name, from, string(raw))
	if err == nil {
		err = RequireOutcome(h)
	}
	if err != nil {
		return Hook{}, err
	}
	switch exists := s.taken(name); {
	case exists && !replace:
		return Hook{}, fmt.Errorf("%s %q already exists (%s); update it instead", s.Noun, name, s.Path(name))
	case !exists && replace:
		return Hook{}, fmt.Errorf("no %s %q to update; add it instead", s.Noun, name)
	}
	if h.Program != nil {
		out, err := s.programs().Write(name, from, raw, s.programs().Exists(name))
		if err == nil {
			_ = os.Remove(s.promptPath(name))
		}
		return out, err
	}
	if err := os.MkdirAll(s.Prompts(), 0o700); err != nil {
		return Hook{}, err
	}
	if err := atomicfile.Write(s.promptPath(name), raw); err != nil {
		return Hook{}, err
	}
	if s.programs().Exists(name) {
		if _, err := s.programs().Delete(name); err != nil {
			return Hook{}, err
		}
	}
	return s.readPrompt(name)
}

func (s Store) Delete(name string) (string, error) {
	if p := s.promptPath(name); names.Valid(name) && exists(p) {
		return p, os.Remove(p)
	}
	return s.programs().Delete(name)
}

func Partials(dir string) (*prompts.Set, error) {
	return prompts.Load(Store{Dir: dir}.Prompts())
}

func RequireOutcome(r Hook) error {
	if r.Prompt == nil {
		return nil
	}
	return prompts.RequireOutcome(*r.Prompt)
}

func (s Store) Add(name, from string, replace bool) (Hook, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return Hook{}, err
	}
	return s.Write(name, from, raw, replace)
}
