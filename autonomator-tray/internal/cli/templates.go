package cli

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var OverrideTimeout = 30 * time.Minute

func (c CLI) TemplateUpdates() ([]contract.TemplateUpdate, error) {
	var out []contract.TemplateUpdate
	return out, c.call(&out, "templates", "outdated")
}

func (c CLI) OverrideTemplates(names ...string) (contract.OverrideOutput, error) {
	var out contract.OverrideOutput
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
	var out contract.SkipOutput
	return c.call(&out, append([]string{"templates", "skip"}, names...)...)
}
