package streams

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/former"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const (
	DescriptionFile       = "stream.yaml"
	FormerDescriptionFile = "watcher.yaml"
)

const (
	ModePoll = "poll"
	ModeLive = "live"
)

const (
	DefaultInterval = time.Minute
	MinInterval     = 5 * time.Second
	DefaultTimeout  = 30 * time.Second
)

type Stream struct {
	Name              string
	Dir, Path         string
	Description       string
	Mode              string
	Interval, Timeout time.Duration
	Program           programs.Program
	Events            []EventType
	Source            string
}

type EventType struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

const MaxLabel = 80

func (w Stream) Declared() bool { return len(w.Events) > 0 }

func (w Stream) Declares(t string) bool {
	if !w.Declared() {
		return true
	}
	_, ok := w.Label(t)
	return ok
}

func (w Stream) Label(t string) (string, bool) {
	for _, e := range w.Events {
		if e.Type == t {
			return e.Label, true
		}
	}
	return "", false
}

func (w Stream) Types() []string {
	out := make([]string, len(w.Events))
	for i, e := range w.Events {
		out[i] = e.Type
	}
	return out
}

type eventList struct {
	set    bool
	events []EventType
}

func (l *eventList) UnmarshalYAML(n *yaml.Node) error {
	l.set = true
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: events: each event type with its label, like `key.end: End key pressed`", n.Line)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch {
		case k.Kind != yaml.ScalarNode || !ValidType(k.Value):
			return fmt.Errorf("line %d: events: %q isn't an event type: letters, digits and . _ : / - (up to 100), like meeting.started", k.Line, k.Value)
		case seen[k.Value]:
			return fmt.Errorf("line %d: events: %s twice", k.Line, k.Value)
		case v.Kind != yaml.ScalarNode || v.Tag == "!!null" || strings.TrimSpace(v.Value) == "":
			return fmt.Errorf("line %d: events.%s: its label, what it means in words (like End key pressed)", v.Line, k.Value)
		case strings.ContainsAny(v.Value, "\r\n") || len([]rune(v.Value)) > MaxLabel:
			return fmt.Errorf("line %d: events.%s: a label is one line of at most %d characters", v.Line, k.Value, MaxLabel)
		}
		seen[k.Value] = true
		l.events = append(l.events, EventType{Type: k.Value, Label: strings.TrimSpace(v.Value)})
	}
	return nil
}

type file struct {
	Name        string            `yaml:"name"`
	Description string            `yaml:"description"`
	Executable  string            `yaml:"executable"`
	Args        []string          `yaml:"args"`
	Mode        string            `yaml:"mode"`
	Interval    string            `yaml:"interval"`
	Timeout     string            `yaml:"timeout"`
	Secrets     []programs.Secret `yaml:"secrets"`
	Permissions []string          `yaml:"permissions"`
	Events      eventList         `yaml:"events"`
	Needs       []string          `yaml:"needs"`
	StopGrace   string            `yaml:"stop-grace"`
}

var Fields = []programs.Field{
	{Name: "executable", Type: "path", Description: "Required. The executable, relative to this file's folder (or absolute). It's copied when the stream is added."},
	{Name: "mode", Type: "poll or live", Description: "Required. poll: run every interval, printing what's new since its cursor, then exit (a discrete stream: an event shows up to an interval late). live: run once and keep printing events as they happen; started again when it ends. stream is live's former name."},
	{Name: "events", Type: "map", Description: "The events it prints: each type with its label, what it means in words (key.end: End key pressed). A hook picks its on.type from them, and its windows say the label; an event of another type is dropped. Left out, it may print any type."},
	{Name: "description", Type: "string", Description: "What it watches, in a line."},
	{Name: "name", Type: "string", Description: "Its name; when given, it must be the name it's added as."},
	{Name: "args", Type: "list", Description: "Arguments passed every time it starts."},
	{Name: "interval", Type: "duration", Description: "poll only: how often it's run (default 1m, at least 5s)."},
	{Name: "timeout", Type: "duration", Description: "poll only: how long one poll may take before it's stopped (default 30s)."},
	{Name: "secrets", Type: "list", Description: "Secrets it's given as environment variables: name, and optionally env and prompt."},
	programs.StopGraceField,
	programs.PermissionsField, programs.NeedsField,
}

func ValidName(name string) bool { return programs.ValidName(name) }

func Parse(name, source string) (Stream, error) {
	if err := programs.CheckName("a stream", name, source); err != nil {
		return Stream{}, err
	}
	var f file
	if err := yamlfile.DecodeStrict([]byte(source), &f); err != nil {
		return Stream{}, fmt.Errorf("%s: %w", DescriptionFile, err)
	}
	if f.Name != "" && f.Name != name {
		return Stream{}, fmt.Errorf("%s names it %q, not %q", DescriptionFile, f.Name, name)
	}
	if f.Events.set && len(f.Events.events) == 0 {
		return Stream{}, fmt.Errorf("%s: events: list each event type it prints with its label, or leave events out", DescriptionFile)
	}
	w := Stream{Name: name, Description: f.Description, Mode: former.Mode(f.Mode), Interval: DefaultInterval, Timeout: DefaultTimeout,
		Events: f.Events.events, Source: source}
	switch w.Mode {
	case ModePoll:
	case ModeLive:
		if f.Interval != "" || f.Timeout != "" {
			return Stream{}, fmt.Errorf("%s: interval and timeout are for a poll stream", DescriptionFile)
		}
	case "":
		return Stream{}, fmt.Errorf("%s: mode is required: poll or live", DescriptionFile)
	default:
		return Stream{}, fmt.Errorf("%s: mode %q: poll or live", DescriptionFile, f.Mode)
	}
	var err error
	if f.Interval != "" {
		if w.Interval, err = time.ParseDuration(f.Interval); err != nil || w.Interval < MinInterval {
			return Stream{}, fmt.Errorf("%s: interval %q: a duration of at least %s", DescriptionFile, f.Interval, MinInterval)
		}
	}
	if f.Timeout != "" {
		if w.Timeout, err = time.ParseDuration(f.Timeout); err != nil || w.Timeout <= 0 {
			return Stream{}, fmt.Errorf("%s: timeout %q: a duration, like 30s", DescriptionFile, f.Timeout)
		}
	}
	no := false
	if w.Program, err = programs.Build(name, DescriptionFile, programs.Spec{
		Description: f.Description, Executable: f.Executable, Args: f.Args, Writes: &no, Secrets: f.Secrets, Permissions: f.Permissions, Needs: f.Needs, StopGrace: f.StopGrace, Source: source, Kind: programs.KindStream,
	}); err != nil {
		return Stream{}, err
	}
	return w, nil
}

func In(store string) programs.Folder[Stream] {
	return programs.Folder[Stream]{Dir: store, Noun: "stream", Create: "add", Read: load,
		File: descriptionFile,
		Check: func(name, from string, raw []byte) (string, []string, error) {
			w, err := Parse(name, string(raw))
			return DescriptionFile, []string{programs.ExecutableBeside(from, w.Source)}, err
		}}
}

func descriptionFile(dir string) string {
	if former := filepath.Join(dir, FormerDescriptionFile); !exists(filepath.Join(dir, DescriptionFile)) && exists(former) {
		return former
	}
	return filepath.Join(dir, DescriptionFile)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func load(dir string) (Stream, error) {
	name := filepath.Base(dir)
	file := descriptionFile(dir)
	raw, err := os.ReadFile(file)
	if err != nil {
		return Stream{}, err
	}
	w, err := Parse(name, string(raw))
	if err != nil {
		return Stream{}, err
	}
	if w.Program, err = programs.Locate(w.Program, dir, filepath.Base(file)); err != nil {
		return Stream{}, err
	}
	w.Dir, w.Path = dir, w.Program.Path
	return w, nil
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "streams") }

func FormerDir(dataDir string) string { return filepath.Join(dataDir, "watchers") }
