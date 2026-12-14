package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const StreamFile = "stream.yaml"

type eventList struct {
	set    bool
	events []streams.EventType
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
		case k.Kind != yaml.ScalarNode || !streams.ValidType(k.Value):
			return fmt.Errorf("line %d: events: %q isn't an event type: letters, digits and . _ : / - (up to 100), like meeting.started", k.Line, k.Value)
		case seen[k.Value]:
			return fmt.Errorf("line %d: events: %s twice", k.Line, k.Value)
		case v.Kind != yaml.ScalarNode || v.Tag == "!!null" || strings.TrimSpace(v.Value) == "":
			return fmt.Errorf("line %d: events.%s: its label, what it means in words (like End key pressed)", v.Line, k.Value)
		case strings.ContainsAny(v.Value, "\r\n") || len([]rune(v.Value)) > streams.MaxLabel:
			return fmt.Errorf("line %d: events.%s: a label is one line of at most %d characters", v.Line, k.Value, streams.MaxLabel)
		}
		seen[k.Value] = true
		l.events = append(l.events, streams.EventType{Type: k.Value, Label: strings.TrimSpace(v.Value)})
	}
	return nil
}

type streamFileKeys struct {
	programs.File `yaml:",inline"`
	Mode          string    `yaml:"mode"`
	Interval      string    `yaml:"interval"`
	Timeout       string    `yaml:"timeout"`
	Events        eventList `yaml:"events"`
}

var StreamFields = append([]programs.Field{
	{Name: "mode", Type: "poll or live", Description: "Required. poll: run every interval, printing what's new since its cursor, then exit (a discrete stream: an event shows up to an interval late). live: run once and keep printing events as they happen; started again when it ends."},
	{Name: "events", Type: "map", Description: "The events it prints: each type with its label, what it means in words (key.end: End key pressed). A " + edge.EventNoun + " listening to it picks its on.type from them, and its windows say the label; an event of another type is dropped. Left out, it may print any type."},
	{Name: "interval", Type: "duration", Description: "poll only: how often it's run (default 1m, at least 5s)."},
	{Name: "timeout", Type: "duration", Description: "poll only: how long one poll may take before it's stopped (default 30s)."},
}, programs.FieldsWithout("writes", "holds")...)

func ParseStream(name, source string) (streams.Stream, error) {
	if err := programs.CheckName("a stream", name, source); err != nil {
		return streams.Stream{}, err
	}
	var f streamFileKeys
	if err := yamlfile.DecodeStrict([]byte(source), &f); err != nil {
		return streams.Stream{}, fmt.Errorf("%s: %w", StreamFile, err)
	}
	if len(f.Holds) > 0 {
		return streams.Stream{}, fmt.Errorf("%s: holds is for an "+edge.Noun+": a stream runs while "+edge.EventNouns+" listen, so it can't hold an app closed", StreamFile)
	}
	if f.Events.set && len(f.Events.events) == 0 {
		return streams.Stream{}, fmt.Errorf("%s: events: list each event type it prints with its label, or leave events out", StreamFile)
	}
	parsed := streams.Stream{Name: name, Description: f.Description, Mode: f.Mode, Interval: streams.DefaultInterval, Timeout: streams.DefaultTimeout,
		Events: f.Events.events, Source: source}
	switch parsed.Mode {
	case streams.ModePoll:
	case streams.ModeLive:
		if f.Interval != "" || f.Timeout != "" {
			return streams.Stream{}, fmt.Errorf("%s: interval and timeout are for a poll stream", StreamFile)
		}
	case "":
		return streams.Stream{}, fmt.Errorf("%s: mode is required: poll or live", StreamFile)
	default:
		return streams.Stream{}, fmt.Errorf("%s: mode %q: poll or live", StreamFile, f.Mode)
	}
	var err error
	if f.Interval != "" {
		if parsed.Interval, err = time.ParseDuration(f.Interval); err != nil || parsed.Interval < streams.MinInterval {
			return streams.Stream{}, fmt.Errorf("%s: interval %q: a duration of at least %s", StreamFile, f.Interval, streams.MinInterval)
		}
	}
	if f.Timeout != "" {
		if parsed.Timeout, err = time.ParseDuration(f.Timeout); err != nil || parsed.Timeout <= 0 {
			return streams.Stream{}, fmt.Errorf("%s: timeout %q: a duration, like 30s", StreamFile, f.Timeout)
		}
	}
	no := false
	if parsed.Program, err = programs.Build(name, StreamFile, f.File, &no, source); err != nil {
		return streams.Stream{}, err
	}
	return parsed, nil
}

func StreamsIn(store string) programs.Folder[streams.Stream] {
	return programs.Folder[streams.Stream]{Dir: store, Noun: "stream", Create: "add", Read: loadStream,
		File: streamFile,
		Check: func(name, from string, raw []byte) (string, []string, error) {
			parsed, err := ParseStream(name, string(raw))
			return StreamFile, []string{programs.ExecutableBeside(from, parsed.Source)}, err
		}}
}

func streamFile(dir string) string { return filepath.Join(dir, StreamFile) }

func loadStream(dir string) (streams.Stream, error) {
	name := filepath.Base(dir)
	file := streamFile(dir)
	raw, err := os.ReadFile(file)
	if err != nil {
		return streams.Stream{}, err
	}
	parsed, err := ParseStream(name, string(raw))
	if err != nil {
		return streams.Stream{}, err
	}
	if parsed.Program, err = programs.Locate(parsed.Program, dir, filepath.Base(file)); err != nil {
		return streams.Stream{}, err
	}
	parsed.Dir, parsed.Path = dir, parsed.Program.Path
	return parsed, nil
}
