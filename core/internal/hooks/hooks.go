package hooks

import (
	"errors"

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

func (e Expect) Expectation() (occurrence.Expectation, error) {
	grace, err := settings.ParseDuration(e.Grace)
	if err == nil && grace <= 0 {
		err = errors.New("want a positive duration")
	}
	return occurrence.Expectation{Schedule: occurrence.Schedule(e.Schedule), Grace: grace}, err
}

type Definition struct {
	installation.File
	On      *On
	Expect  *Expect
	Batch   bool
	Prompt  *prompts.Prompt
	Program *programs.Program
	Values  map[string]any
	Stored  Stored
}

type Stored struct{ Section, Data, Secret string }

func (s Stored) Key(name, field string) string { return s.Section + "." + name + "." + field }

type Folder struct {
	Hooks    []Definition
	Broken   []installation.Broken
	Partials *prompts.Set
}

func (r Definition) Settings() []settings.Setting { return r.SettingsAt(r.Stored.Key(r.Name(), "")) }

func (r Definition) SettingsAt(prefix string) []settings.Setting {
	enabled := settings.ScheduleEnabled
	if r.On != nil {
		enabled = settings.EventEnabled
	}
	out := settings.FieldSettings(prefix, r.Values, enabled, r.triggerFields(), settings.RunFields)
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
