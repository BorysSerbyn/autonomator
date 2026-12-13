package streams

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const (
	DescriptionFile = "stream.yaml"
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

func (s Stream) Declared() bool { return len(s.Events) > 0 }

func (s Stream) Declares(t string) bool {
	if !s.Declared() {
		return true
	}
	_, ok := s.Label(t)
	return ok
}

func (s Stream) Label(t string) (string, bool) {
	for _, e := range s.Events {
		if e.Type == t {
			return e.Label, true
		}
	}
	return "", false
}

func (s Stream) Types() []string {
	out := make([]string, len(s.Events))
	for i, e := range s.Events {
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
	programs.File `yaml:",inline"`
	Mode          string    `yaml:"mode"`
	Interval      string    `yaml:"interval"`
	Timeout       string    `yaml:"timeout"`
	Events        eventList `yaml:"events"`
}

var Fields = append([]programs.Field{
	{Name: "mode", Type: "poll or live", Description: "Required. poll: run every interval, printing what's new since its cursor, then exit (a discrete stream: an event shows up to an interval late). live: run once and keep printing events as they happen; started again when it ends."},
	{Name: "events", Type: "map", Description: "The events it prints: each type with its label, what it means in words (key.end: End key pressed). A " + vocabulary.ClockNoun + " on its events picks its on.type from them, and its windows say the label; an event of another type is dropped. Left out, it may print any type."},
	{Name: "interval", Type: "duration", Description: "poll only: how often it's run (default 1m, at least 5s)."},
	{Name: "timeout", Type: "duration", Description: "poll only: how long one poll may take before it's stopped (default 30s)."},
}, programs.FieldsWithout("writes", "holds")...)

func Parse(name, source string) (Stream, error) {
	if err := programs.CheckName("a stream", name, source); err != nil {
		return Stream{}, err
	}
	var f file
	if err := yamlfile.DecodeStrict([]byte(source), &f); err != nil {
		return Stream{}, fmt.Errorf("%s: %w", DescriptionFile, err)
	}
	if len(f.Holds) > 0 {
		return Stream{}, fmt.Errorf("%s: holds is for a "+vocabulary.ClockNoun+": a stream runs while "+vocabulary.ClockNouns+" listen, so it can't hold an app closed", DescriptionFile)
	}
	if f.Events.set && len(f.Events.events) == 0 {
		return Stream{}, fmt.Errorf("%s: events: list each event type it prints with its label, or leave events out", DescriptionFile)
	}
	parsed := Stream{Name: name, Description: f.Description, Mode: f.Mode, Interval: DefaultInterval, Timeout: DefaultTimeout,
		Events: f.Events.events, Source: source}
	switch parsed.Mode {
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
		if parsed.Interval, err = time.ParseDuration(f.Interval); err != nil || parsed.Interval < MinInterval {
			return Stream{}, fmt.Errorf("%s: interval %q: a duration of at least %s", DescriptionFile, f.Interval, MinInterval)
		}
	}
	if f.Timeout != "" {
		if parsed.Timeout, err = time.ParseDuration(f.Timeout); err != nil || parsed.Timeout <= 0 {
			return Stream{}, fmt.Errorf("%s: timeout %q: a duration, like 30s", DescriptionFile, f.Timeout)
		}
	}
	no := false
	if parsed.Program, err = programs.Build(name, DescriptionFile, f.File, &no, source); err != nil {
		return Stream{}, err
	}
	return parsed, nil
}

func In(store string) programs.Folder[Stream] {
	return programs.Folder[Stream]{Dir: store, Noun: "stream", Create: "add", Read: load,
		File: descriptionFile,
		Check: func(name, from string, raw []byte) (string, []string, error) {
			parsed, err := Parse(name, string(raw))
			return DescriptionFile, []string{programs.ExecutableBeside(from, parsed.Source)}, err
		}}
}

func descriptionFile(dir string) string { return filepath.Join(dir, DescriptionFile) }

func load(dir string) (Stream, error) {
	name := filepath.Base(dir)
	file := descriptionFile(dir)
	raw, err := os.ReadFile(file)
	if err != nil {
		return Stream{}, err
	}
	parsed, err := Parse(name, string(raw))
	if err != nil {
		return Stream{}, err
	}
	if parsed.Program, err = programs.Locate(parsed.Program, dir, filepath.Base(file)); err != nil {
		return Stream{}, err
	}
	parsed.Dir, parsed.Path = dir, parsed.Program.Path
	return parsed, nil
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "streams") }
