package routines

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const (
	PromptFile      = "routine.prompt"
	DescriptionFile = "routine.yaml"
)

var Files = []string{PromptFile, DescriptionFile}

type On struct {
	Stream string `yaml:"stream" json:"stream"`
	Type   string `yaml:"type,omitempty" json:"type,omitempty"`
	Label  string `yaml:"-" json:"label,omitempty" desc:"Label is what its type means, as its stream declares it (\"End key\npressed\"): set by the app from the stream, never written in a routine's\nfile. Absent when it has no type, or its stream declares none."`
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
	case !streams.ValidName(o.Stream):
		return fmt.Errorf("%s: on.stream %q isn't a stream's name", file, o.Stream)
	case o.Type != "" && !streams.ValidType(o.Type):
		return fmt.Errorf("%s: on.type %q: letters, digits and . _ : / -, like meeting.started", file, o.Type)
	}
	return nil
}

type Routine struct {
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

func (r Routine) Settings(prefix string) []settings.Setting {
	out := settings.FieldSettings(prefix, r.File, settings.EnabledFields, r.triggerFields(), settings.RunFields)
	if r.Prompt != nil {
		out = append(out, settings.FieldSettings(prefix, r.File, settings.PromptFields)...)
		for _, p := range r.Prompt.Params {
			out = append(out, p.Setting(prefix))
		}
	}
	return out
}

func (r Routine) triggerFields() []settings.RoutineField {
	if r.On != nil {
		return settings.EventFields
	}
	if _, ok := r.File["schedule"]; ok {
		return settings.ScheduleFields
	}
	return nil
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
	Name        string            `yaml:"name"`
	Description string            `yaml:"description"`
	Executable  string            `yaml:"executable"`
	Args        []string          `yaml:"args"`
	Writes      *bool             `yaml:"writes"`
	Schedule    *string           `yaml:"schedule"`
	On          *On               `yaml:"on"`
	Batch       *bool             `yaml:"batch"`
	Staleness   *string           `yaml:"staleness"`
	Timeout     *string           `yaml:"timeout"`
	EachRun     *string           `yaml:"each-run"`
	CatchUp     *string           `yaml:"catch-up-window"`
	Rate        *int              `yaml:"rate"`
	Secrets     []programs.Secret `yaml:"secrets"`
	Permissions []string          `yaml:"permissions"`
	Needs       []string          `yaml:"needs"`
	Holds       []string          `yaml:"holds"`
	StopGrace   string            `yaml:"stop-grace"`
}

func Parse(name, path, source string) (Routine, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case prompts.Ext:
		return parsePrompt(name, path, source)
	case ".yaml", ".yml":
	default:
		return Routine{}, fmt.Errorf("can't tell what %s is: give a .prompt file or a program's %s", path, DescriptionFile)
	}
	if err := programs.CheckName("a routine", name, source); err != nil {
		return Routine{}, err
	}
	var f file
	if err := yamlfile.DecodeStrict([]byte(source), &f); err != nil {
		return Routine{}, fmt.Errorf("%s: %w", DescriptionFile, err)
	}
	switch {
	case f.Name != "" && f.Name != name:
		return Routine{}, fmt.Errorf("%s names it %q, not %q", DescriptionFile, f.Name, name)
	case f.Batch != nil:
		return Routine{}, fmt.Errorf("%s: batch is for a prompt: a program gets one event per run", DescriptionFile)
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
	r := Routine{Name: name, Description: f.Description, On: f.On, File: vals, Source: source}
	if err := r.checkTrigger(DescriptionFile, ""); err != nil {
		return Routine{}, err
	}
	p, err := programs.Build(name, DescriptionFile, programs.Spec{
		Description: f.Description, Executable: f.Executable, Args: f.Args, Writes: f.Writes,
		Secrets: f.Secrets, Permissions: f.Permissions, Needs: f.Needs, Holds: f.Holds, StopGrace: f.StopGrace, Source: source,
	})
	if err != nil {
		return Routine{}, err
	}
	r.Program = &p
	return r, programs.CheckValues(DescriptionFile, r.Settings(""))
}

func (r Routine) checkTrigger(file, prefix string) error {
	has := func(k string) bool { _, ok := r.File[k]; return ok }
	switch {
	case r.On != nil && has("schedule"):
		return fmt.Errorf("%s: %sschedule and %son: it runs on a schedule or on a stream's events, not both", file, prefix, prefix)
	case r.On == nil && has("rate"):
		return fmt.Errorf("%s: %srate is for a routine on events (%son)", file, prefix, prefix)
	case r.On == nil && r.Batch:
		return fmt.Errorf("%s: %sbatch is for a routine on events (%son)", file, prefix, prefix)
	case r.On == nil && has("staleness") && !has("schedule"):
		return fmt.Errorf("%s: %sstaleness needs %sschedule (or %son)", file, prefix, prefix, prefix)
	case r.On != nil:
		return r.On.check(file)
	}
	return nil
}

func parsePrompt(name, path, source string) (Routine, error) {
	p, err := prompts.Parse(path, name, source)
	if err != nil {
		return Routine{}, err
	}
	r := Routine{Name: name, Description: p.Description, Prompt: &p, File: p.File, Source: source}
	if raw, ok := p.File["on"]; ok {
		on, err := onOf(raw)
		if err != nil {
			return Routine{}, err
		}
		r.On = &on
	}
	if v, ok := p.File["batch"]; ok {
		b, ok := v.(bool)
		if !ok {
			return Routine{}, fmt.Errorf("%s.batch: want true or false", prompts.Namespace)
		}
		r.Batch = b
	}
	if err := r.checkTrigger(prompts.Namespace, prompts.Namespace+"."); err != nil {
		return Routine{}, errors.New(strings.TrimPrefix(err.Error(), prompts.Namespace+": "))
	}
	if r.On != nil && len(p.Params) > 0 {
		return Routine{}, fmt.Errorf("%s.parameters: a routine on events has none: it gets its event", prompts.Namespace)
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

func In(store string) programs.Folder[Routine] {
	return programs.Folder[Routine]{Dir: store, Noun: "routine", Create: "create", Read: load,
		File: func(dir string) string {
			if _, err := os.Stat(filepath.Join(dir, PromptFile)); err == nil {
				return filepath.Join(dir, PromptFile)
			}
			return filepath.Join(dir, DescriptionFile)
		},
		Broken: func(dir string) string { return dir },
		Check: func(name, from string, raw []byte) (string, []string, error) {
			r, err := Parse(name, from, string(raw))
			if err == nil {
				err = RequireOutcome(r)
			}
			if err != nil || r.Program == nil {
				return PromptFile, nil, err
			}
			return DescriptionFile, []string{programs.ExecutableBeside(from, r.Source)}, nil
		}}
}

func load(dir string) (Routine, error) {
	name := filepath.Base(dir)
	for _, f := range Files {
		path := filepath.Join(dir, f)
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Routine{}, err
		}
		r, err := Parse(name, path, string(raw))
		if err != nil {
			return Routine{}, err
		}
		r.Dir, r.Path = dir, path
		if r.Prompt != nil {
			r.Prompt.Path = path
		}
		if r.Program != nil {
			p, err := programs.Locate(*r.Program, dir, DescriptionFile)
			if err != nil {
				return Routine{}, err
			}
			r.Program = &p
		}
		return r, nil
	}
	return Routine{}, fmt.Errorf("it has neither %s nor %s", PromptFile, DescriptionFile)
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "routines") }

func RequireOutcome(r Routine) error {
	if r.Prompt == nil {
		return nil
	}
	return prompts.RequireOutcome(*r.Prompt)
}
