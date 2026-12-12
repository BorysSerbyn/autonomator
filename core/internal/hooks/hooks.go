package hooks

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/former"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const (
	PromptFile      = "hook.prompt"
	DescriptionFile = "hook.yaml"
)

type On struct {
	Stream  string `yaml:"stream" json:"stream"`
	Watcher string `yaml:"watcher,omitempty" json:"watcher" desc:"Watcher is Stream under its former name, for apps from before streams;\na hook's file may still give it instead of stream."`
	Type    string `yaml:"type,omitempty" json:"type,omitempty"`
	Label   string `yaml:"-" json:"label,omitempty" desc:"Label is what its type means, as its stream declares it (\"End key\npressed\"): set by the app from the stream, never written in a hook's\nfile. Absent when it has no type, or its stream declares none."`
}

func (o On) MarshalJSON() ([]byte, error) {
	type plain On
	o.Watcher = o.Stream
	return json.Marshal(plain(o))
}

func (o *On) UnmarshalJSON(b []byte) error {
	type plain On
	return former.Unmarshal(b, (*plain)(o))
}

func (o *On) current() {
	o.Stream, o.Watcher = cmp.Or(o.Stream, o.Watcher), ""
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
	if o.Stream != "" && o.Watcher != "" && o.Stream != o.Watcher {
		return fmt.Errorf("%s: on.stream and on.watcher (its former name) name two streams: give on.stream alone", file)
	}
	o.current()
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

type Hook struct {
	Name        string
	Dir, Path   string
	Description string
	On          On
	Batch       bool
	Prompt      *routines.Routine
	Program     *programs.Program
	Source      string
}

func (h Hook) Settings() []settings.Setting {
	if h.Prompt != nil {
		return h.Prompt.Settings()
	}
	return h.Program.Settings()
}

func (h Hook) Key(field string) string { return "hooks." + h.Name + "." + field }

var Fields = []programs.Field{
	{Name: "executable", Type: "path", Description: "Required. The executable, relative to this file's folder (or absolute). It's copied when the hook is added."},
	{Name: "writes", Type: "bool", Description: "Required. Whether it can change anything. A dry run passes --dry-run to one that writes, and runs one that doesn't as it is."},
	{Name: "on", Type: "stream, type", Description: "Required. What it listens for: on.stream, a stream's name, and on.type, one of the event types that stream declares (left out, every type)."},
	{Name: "description", Type: "string", Description: "What it does, in a line."},
	{Name: "name", Type: "string", Description: "Its name; when given, it must be the name it's added as."},
	{Name: "args", Type: "list", Description: "Arguments passed on every run."},
	{Name: "staleness", Type: "duration", Description: "How old an event may be when it would run; older ones are dropped (default 10m)."},
	{Name: "timeout", Type: "duration", Description: "How long a run may take before it's stopped (default 20m)."},
	{Name: "rate", Type: "int", Description: "At most this many runs an hour (default 60); far past it, it's paused."},
	programs.StopGraceField,
	programs.EachRunField, programs.CatchUpWindowField,
	{Name: "secrets", Type: "list", Description: "Secrets it's given as environment variables: name, and optionally env and prompt."},
	programs.PermissionsField, programs.NeedsField, programs.HoldsField,
}

var PromptKeys = []programs.Field{
	{Name: "autonomator.on", Type: "stream, type", Description: "Required. What it listens for: stream, a stream's name, and type, one of the event types that stream declares (left out, every type)."},
	{Name: "autonomator.batch", Type: "bool", Description: "true: one run gets every event that came while it waited for its turn ({{events}}), instead of one run per event."},
}

type file struct {
	Name        string            `yaml:"name"`
	Description string            `yaml:"description"`
	Executable  string            `yaml:"executable"`
	Args        []string          `yaml:"args"`
	Writes      *bool             `yaml:"writes"`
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

func Parse(name, path, source string) (Hook, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case routines.Ext:
		return parsePrompt(name, path, source)
	case ".yaml", ".yml":
	default:
		return Hook{}, fmt.Errorf("can't tell what %s is: give a .prompt file or a program's %s", path, DescriptionFile)
	}
	if err := programs.CheckName("a hook", name, source); err != nil {
		return Hook{}, err
	}
	var f file
	if err := yamlfile.DecodeStrict([]byte(source), &f); err != nil {
		return Hook{}, fmt.Errorf("%s: %w", DescriptionFile, err)
	}
	switch {
	case f.Name != "" && f.Name != name:
		return Hook{}, fmt.Errorf("%s names it %q, not %q", DescriptionFile, f.Name, name)
	case f.On == nil:
		return Hook{}, fmt.Errorf("%s: on is required: on: {stream: <stream>, type: <event type>}", DescriptionFile)
	case f.Batch != nil:
		return Hook{}, fmt.Errorf("%s: batch is for an LLM hook: a program gets one event per run", DescriptionFile)
	}
	if err := f.On.check(DescriptionFile); err != nil {
		return Hook{}, err
	}
	f.On.current()
	vals := map[string]any{}
	for k, v := range map[string]*string{"staleness": f.Staleness, "timeout": f.Timeout, "each-run": f.EachRun, "catch-up-window": f.CatchUp} {
		if v != nil {
			vals[k] = *v
		}
	}
	if f.Rate != nil {
		vals["rate"] = *f.Rate
	}
	p, err := programs.Build(name, DescriptionFile, programs.Spec{
		Description: f.Description, Executable: f.Executable, Args: f.Args, Writes: f.Writes,
		Secrets: f.Secrets, Permissions: f.Permissions, Needs: f.Needs, Holds: f.Holds, StopGrace: f.StopGrace, File: vals, Source: source, Kind: programs.KindHook,
	})
	if err != nil {
		return Hook{}, err
	}
	return Hook{Name: name, Description: f.Description, On: *f.On, Program: &p, Source: source}, nil
}

func parsePrompt(name, path, source string) (Hook, error) {
	r, err := routines.ParseHook(path, name, source)
	if err != nil {
		return Hook{}, err
	}
	h := Hook{Name: name, Description: r.Description, Prompt: &r, Source: source}
	raw, ok := r.HookKeys["on"]
	if !ok {
		return Hook{}, fmt.Errorf("%s.on is required: what it listens for (%s.on: {stream: <stream>, type: <event type>})", routines.Namespace, routines.Namespace)
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return Hook{}, fmt.Errorf("%s.on: want {stream: <stream>, type: <event type>}", routines.Namespace)
	}
	for k, v := range m {
		s, ok := v.(string)
		switch {
		case !ok:
			return Hook{}, fmt.Errorf("%s.on.%s: want text", routines.Namespace, k)
		case k == "stream":
			h.On.Stream = s
		case k == former.Stream:
			h.On.Watcher = s
		case k == "type":
			h.On.Type = s
		default:
			return Hook{}, fmt.Errorf("%s.on: unknown field %q (stream, type)", routines.Namespace, k)
		}
	}
	if err := h.On.check(routines.Namespace + ".on"); err != nil {
		return Hook{}, errors.New(strings.TrimPrefix(err.Error(), routines.Namespace+".on: "))
	}
	h.On.current()
	if v, ok := r.HookKeys["batch"]; ok {
		b, ok := v.(bool)
		if !ok {
			return Hook{}, fmt.Errorf("%s.batch: want true or false", routines.Namespace)
		}
		h.Batch = b
	}
	return h, nil
}

func In(store string) programs.Folder[Hook] {
	return programs.Folder[Hook]{Dir: store, Noun: "hook", Create: "add", Read: load,
		File: func(dir string) string {
			if _, err := os.Stat(filepath.Join(dir, PromptFile)); err == nil {
				return filepath.Join(dir, PromptFile)
			}
			return filepath.Join(dir, DescriptionFile)
		},
		Broken: func(dir string) string { return dir },
		Check: func(name, from string, raw []byte) (string, []string, error) {
			h, err := Parse(name, from, string(raw))
			if err == nil {
				err = RequireOutcome(h)
			}
			if err != nil || h.Program == nil {
				return PromptFile, nil, err
			}
			return DescriptionFile, []string{programs.ExecutableBeside(from, h.Source)}, nil
		}}
}

func load(dir string) (Hook, error) {
	name := filepath.Base(dir)
	for _, f := range []string{PromptFile, DescriptionFile} {
		path := filepath.Join(dir, f)
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Hook{}, err
		}
		h, err := Parse(name, path, string(raw))
		if err != nil {
			return Hook{}, err
		}
		h.Dir, h.Path = dir, path
		if h.Program != nil {
			p, err := programs.Locate(*h.Program, dir, DescriptionFile)
			if err != nil {
				return Hook{}, err
			}
			h.Program = &p
		}
		return h, nil
	}
	return Hook{}, fmt.Errorf("it has neither %s nor %s", PromptFile, DescriptionFile)
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "hooks") }

func RequireOutcome(h Hook) error {
	if h.Prompt == nil {
		return nil
	}
	return routines.RequireOutcome(*h.Prompt)
}
