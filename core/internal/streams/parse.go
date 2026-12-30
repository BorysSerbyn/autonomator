package streams

import (
	"fmt"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const File = "stream.yaml"

type eventList struct {
	set    bool
	events Events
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

type fileKeys struct {
	Described     installation.Keys `yaml:",inline"`
	programs.Keys `yaml:",inline"`
	Mode          string    `yaml:"mode"`
	Interval      string    `yaml:"interval"`
	Timeout       string    `yaml:"timeout"`
	Events        eventList `yaml:"events"`
}

func Parse(name, path, source string) (Definition, error) {
	var f fileKeys
	file, err := installation.Describe("a stream", name, path, source, &f, &f.Described)
	if err != nil {
		return Definition{}, err
	}
	if len(f.Holds) > 0 {
		return Definition{}, said.Errorf("%s: holds is for an %s: a stream runs while anything listens to it, so it can't hold an app closed", File, said.NounOf("automations"))
	}
	if len(f.Datasets) > 0 {
		return Definition{}, said.Errorf("%s: datasets is for an %s: a stream only says what happened, and what acts on it writes it down", File, said.NounOf("automations"))
	}
	if f.Events.set && len(f.Events.events) == 0 {
		return Definition{}, fmt.Errorf("%s: events: list each event type it prints with its label, or leave events out", File)
	}
	parsed := Definition{File: file, Mode: f.Mode, Interval: DefaultInterval, Timeout: DefaultTimeout, Events: f.Events.events}
	switch parsed.Mode {
	case ModePoll:
	case ModeLive:
		if f.Interval != "" || f.Timeout != "" {
			return Definition{}, fmt.Errorf("%s: interval and timeout are for a poll stream", File)
		}
	case "":
		return Definition{}, fmt.Errorf("%s: mode is required: poll or live", File)
	default:
		return Definition{}, fmt.Errorf("%s: mode %q: poll or live", File, f.Mode)
	}
	if f.Interval != "" {
		if parsed.Interval, err = time.ParseDuration(f.Interval); err != nil || parsed.Interval < MinInterval {
			return Definition{}, fmt.Errorf("%s: interval %q: a duration of at least %s", File, f.Interval, MinInterval)
		}
	}
	if f.Timeout != "" {
		if parsed.Timeout, err = time.ParseDuration(f.Timeout); err != nil || parsed.Timeout <= 0 {
			return Definition{}, fmt.Errorf("%s: timeout %q: a duration, like 30s", File, f.Timeout)
		}
	}
	no := false
	if parsed.Program, err = programs.Build(File, f.Keys, &no); err != nil {
		return Definition{}, err
	}
	return parsed, nil
}
