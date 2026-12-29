package automations

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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

type Expect struct {
	Schedule string `yaml:"schedule" json:"schedule" desc:"Schedule is when its events are expected (cron, local time): each\nscheduled time opens a window."`
	Grace    string `yaml:"grace" json:"grace" desc:"Grace is how long each window stays open: one that closes with no\nevent heard gives it a missed event."`
}

func (e Expect) Expectation(key string) (occurrence.Expectation, error) {
	if e.Schedule == "" || e.Grace == "" {
		return occurrence.Expectation{}, fmt.Errorf("%s needs schedule (cron: a window opens at each of its times) and grace (a duration: how long each stays open)", key)
	}
	_, err := (settings.Setting{Key: key + ".schedule", Type: settings.TypeCron}).Parse(e.Schedule)
	if err == nil {
		_, err = (settings.Setting{Key: key + ".grace", Type: settings.TypeDuration}).Parse(e.Grace)
	}
	grace, _ := settings.ParseDuration(e.Grace)
	return occurrence.Expectation{Schedule: occurrence.Schedule(e.Schedule), Grace: grace}, err
}

type Definition struct {
	installation.File
	On       *On
	Expect   *Expect
	Batch    bool
	ReliesOn []string
	Prompt   *prompts.Prompt
	Program  *programs.Program
	Values   map[string]any
}

const (
	Scheduled = "routines"
	OnEvents  = "hooks"
)

func (r Definition) Section() string {
	if r.On != nil {
		return OnEvents
	}
	return Scheduled
}

const keySection = "automations"

func Key(name, field string) string { return keySection + "." + name + "." + field }

func KeyOf(key string) (name, field string, ok bool) {
	section, rest, _ := strings.Cut(key, ".")
	name, field, _ = strings.Cut(rest, ".")
	return name, field, slices.Contains([]string{keySection, Scheduled, OnEvents}, section) && name != "" && field != ""
}

func (r Definition) Key(field string) string { return Key(r.Name(), field) }

func (r Definition) Settings() []settings.Setting { return r.SettingsAt(r.Key("")) }

func (r Definition) With(chosen map[string]string) (settings.Values, error) {
	saved := make(map[string]any, len(chosen))
	for field, text := range chosen {
		saved[r.Key(field)] = text
	}
	return settings.ValuesOf(r.Settings(), saved)
}

func (r Definition) SettingsAt(prefix string) []settings.Setting {
	out := settings.FieldSettings(prefix, r.Values, r.triggerFields(), settings.RunFields)
	if r.Prompt != nil {
		out = append(out, settings.FieldSettings(prefix, r.Values, settings.PromptFields)...)
		for _, p := range r.Prompt.Params {
			out = append(out, p.Setting(prefix))
		}
	}
	return out
}

func (r Definition) triggerFields() []settings.Field {
	if r.On != nil {
		return settings.EventFields
	}
	return settings.ScheduleFields
}

func RequireOutcome(r Definition) error {
	if r.Prompt == nil {
		return nil
	}
	return prompts.RequireOutcome(*r.Prompt)
}
