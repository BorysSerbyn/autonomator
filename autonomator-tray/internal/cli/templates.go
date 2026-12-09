package cli

import (
	"encoding/json"
	"fmt"
	"time"
)

var OverrideTimeout = 30 * time.Minute

type TemplateUpdate struct {
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	Template         string   `json:"template"`
	InstalledVersion string   `json:"installedVersion,omitempty"`
	Version          string   `json:"version,omitempty"`
	Changes          string   `json:"changes,omitempty"`
	Edited           string   `json:"edited"`
	Skipped          bool     `json:"skipped,omitempty"`
	Blocked          string   `json:"blocked,omitempty"`
	With             []string `json:"with,omitempty"`
}

type Overridden struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Version string `json:"version,omitempty"`
	Trusted bool   `json:"trusted"`
}

type OverrideOutput struct {
	Overridden []Overridden `json:"overridden"`
}

type SkipOutput struct {
	Skipped []string `json:"skipped"`
}

func (c CLI) TemplateUpdates() ([]TemplateUpdate, error) {
	var out []TemplateUpdate
	return out, c.call(&out, "templates", "outdated")
}

func (c CLI) OverrideTemplates(names ...string) (OverrideOutput, error) {
	var out OverrideOutput
	stdout, err := c.exec(OverrideTimeout, append(append([]string{"templates", "override"}, names...), "--json"))
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(stdout, &out); err != nil {
		return out, &Failure{Message: fmt.Sprintf("%s answered something unexpected: %v", c.Command, err)}
	}
	return out, nil
}

func (c CLI) SkipTemplateUpdates(names ...string) error {
	var out SkipOutput
	return c.call(&out, append([]string{"templates", "skip"}, names...)...)
}
