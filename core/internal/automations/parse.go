package automations

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func checkOn(o On, file string) error {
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
	{Name: prompts.ReliesOnKey, Type: "list", Description: prompts.ReliesOnMeans},
	{Name: "timeout", Type: "duration", Description: "How long a run may take before it's stopped (default 20m)."},
	programs.EachRunField, programs.CatchUpWindowField,
}

type file struct {
	Described     installation.Keys `yaml:",inline"`
	programs.Keys `yaml:",inline"`
	Writes        *bool    `yaml:"writes"`
	Schedule      *string  `yaml:"schedule"`
	On            *On      `yaml:"on"`
	Expect        *Expect  `yaml:"expect"`
	Batch         *bool    `yaml:"batch"`
	ReliesOn      []string `yaml:"relies-on"`
	Staleness     *string  `yaml:"staleness"`
	Timeout       *string  `yaml:"timeout"`
	EachRun       *string  `yaml:"each-run"`
	CatchUp       *string  `yaml:"catch-up-window"`
	Rate          *int     `yaml:"rate"`
}

func Parse(name, path, source string) (Definition, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case prompts.Ext:
		return parsePrompt(name, path, source)
	case ".yaml", ".yml":
	default:
		return Definition{}, fmt.Errorf("can't tell what %s is: give a .prompt file or a program's .yaml file", path)
	}
	base := filepath.Base(path)
	var f file
	desc, err := installation.Describe(said.T("an ", said.NounOf("")), name, path, source, &f, &f.Described)
	if err != nil {
		return Definition{}, err
	}
	if f.Batch != nil {
		return Definition{}, fmt.Errorf("%s: batch is for a prompt: a program gets one event per run", base)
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
	r := Definition{File: desc, On: f.On, Expect: f.Expect, ReliesOn: f.ReliesOn, Values: vals}
	if err := errors.Join(checkTrigger(r, base, ""), checkReliesOn(r.ReliesOn, base+": ")); err != nil {
		return Definition{}, err
	}
	p, err := programs.Build(base, f.Keys, f.Writes)
	if err != nil {
		return Definition{}, err
	}
	r.Program = &p
	return r, programs.CheckValues(base, r.SettingsAt(""))
}

func checkReliesOn(them []string, prefix string) error {
	for i, name := range them {
		switch {
		case !names.Valid(name):
			return said.Errorf("%s%s: %q isn't the name of an %s", prefix, prompts.ReliesOnKey, name, said.NounOf(""))
		case slices.Contains(them[:i], name):
			return fmt.Errorf("%s%s: %s is listed twice", prefix, prompts.ReliesOnKey, name)
		}
	}
	return nil
}

func checkTrigger(r Definition, file, prefix string) error {
	has := func(k string) bool { _, ok := r.Values[k]; return ok }
	switch {
	case r.On != nil && has("schedule"):
		return fmt.Errorf("%s: %sschedule and %son: it runs on a schedule or on a stream's events, not both", file, prefix, prefix)
	case r.On == nil && has("rate"):
		return said.Errorf("%s: %srate is for a %s (one on events: %son)", file, prefix, said.NounOf(OnEvents), prefix)
	case r.On == nil && r.Batch:
		return said.Errorf("%s: %sbatch is for a %s (one on events: %son)", file, prefix, said.NounOf(OnEvents), prefix)
	case r.On == nil && has("staleness") && !has("schedule"):
		return fmt.Errorf("%s: %sstaleness needs %sschedule (or %son)", file, prefix, prefix, prefix)
	case r.On == nil && r.Expect != nil:
		return said.Errorf("%s: %sexpect is for a %s (one on events: %son)", file, prefix, said.NounOf(OnEvents), prefix)
	case r.On == nil:
		return nil
	}
	if err := checkOn(*r.On, file); err != nil || r.Expect == nil {
		return err
	}
	if _, err := r.Expect.Expectation(prefix + "expect"); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func parsePrompt(name, path, source string) (Definition, error) {
	p, err := prompts.Parse(path, name, source)
	if err != nil {
		return Definition{}, err
	}
	r := Definition{File: p.File, Prompt: &p.Prompt, Values: p.Values}
	if raw, ok := p.Values["on"]; ok {
		on, err := onOf(raw)
		if err != nil {
			return Definition{}, err
		}
		r.On = &on
	}
	if raw, ok := p.Values["expect"]; ok {
		e, err := expectOf(raw)
		if err != nil {
			return Definition{}, err
		}
		r.Expect = &e
	}
	if raw, ok := p.Values[prompts.ReliesOnKey]; ok {
		if r.ReliesOn, err = namesIn(raw); err != nil {
			return Definition{}, err
		}
		if err := checkReliesOn(r.ReliesOn, prompts.Namespace+"."); err != nil {
			return Definition{}, err
		}
	}
	if v, ok := p.Values["batch"]; ok {
		b, ok := v.(bool)
		if !ok {
			return Definition{}, fmt.Errorf("%s.batch: want true or false", prompts.Namespace)
		}
		r.Batch = b
	}
	if err := checkTrigger(r, prompts.Namespace, prompts.Namespace+"."); err != nil {
		return Definition{}, errors.New(strings.TrimPrefix(err.Error(), prompts.Namespace+": "))
	}
	if r.On != nil && len(p.Params) > 0 {
		return Definition{}, said.Errorf("%s.parameters: a %s (on events) has none: it gets its event", prompts.Namespace, said.NounOf(OnEvents))
	}
	return r, programs.CheckValues(path, r.SettingsAt(""))
}

func namesIn(raw any) (them []string, err error) {
	list, isList := raw.([]any)
	for _, each := range list {
		name, isText := each.(string)
		isList = isList && isText
		them = append(them, name)
	}
	if !isList {
		return nil, fmt.Errorf("%s.%s: want a list of names", prompts.Namespace, prompts.ReliesOnKey)
	}
	return them, nil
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

func expectOf(raw any) (Expect, error) {
	var e Expect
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
