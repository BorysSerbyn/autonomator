package engine

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

var formerLimits = map[string]string{"llm.usage-limit": usage.LimitField, "llm.budget.window": usage.WindowField,
	"llm.budget.window-usd": usage.WindowBudgetField, "llm.budget.weekly-usd": usage.WeeklyBudgetField}

var formerLimitLine = regexp.MustCompile(`(?m)^[ \t]*["']?llm\.(?:usage-limit|budget\.)`)

func limitsWithTheirProvider(a *App, _ secrets.Store) error {
	l := a.Layout
	if !exists(l.Config()) {
		return nil
	}
	saved, err := (settings.Store{Path: l.Config()}).Saved()
	if err != nil {
		if raw, _ := os.ReadFile(l.Config()); !formerLimitLine.Match(raw) {
			return nil
		}
		return leftAsIs(fmt.Errorf("the LLM limits the config file sets: %w", err))
	}
	set := map[string]string{}
	for key, field := range formerLimits {
		if v, there := saved[key]; there {
			set[field] = settings.Setting{}.Text(v)
		}
	}
	if len(set) == 0 {
		return nil
	}
	names, err := providers.Names(l.Providers())
	left, homeless := []error{err}, maps.Clone(set)
	for _, name := range names {
		d, err := providers.ReadIn(l.Providers(), name)
		if err != nil {
			left = append(left, fmt.Errorf("the LLM limits of %s: %w", name, err))
			continue
		}
		for _, field := range slices.Sorted(maps.Keys(set)) {
			if (field == usage.LimitField) != (name == formerClaudeCode) || name != formerClaudeCode && api.Protocol(d.API.URL) != api.AnthropicProtocol {
				continue
			}
			if err := providers.Set(l.Providers(), name, field, set[field]); err != nil {
				left = append(left, fmt.Errorf("the %s of %s: %w", field, name, err))
			}
			delete(homeless, field)
		}
	}
	if err := errors.Join(append(left, a.saysWhichLimitsWent(homeless))...); err != nil {
		return leftAsIs(err)
	}
	return yamlfile.EditSection(l.Config(), "settings", func(section *yaml.Node) error {
		for key := range formerLimits {
			yamlfile.Delete(section, key)
		}
		return nil
	})
}

func (a *App) saysWhichLimitsWent(homeless map[string]string) error {
	if len(homeless) == 0 {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return err
	}
	adds := map[string][]string{}
	for _, field := range slices.Sorted(maps.Keys(homeless)) {
		on := "anthropic"
		if field == usage.LimitField {
			on = formerClaudeCode
		}
		adds[on] = append(adds[on], "--"+field, homeless[field])
	}
	for _, on := range slices.Sorted(maps.Keys(adds)) {
		_, err = g.notifyTool().file(reporters.Notice{Notification: notifications.Notification{At: time.Now(), Source: notifications.SourceSystem,
			Title:  "A limit you set has no provider to be on",
			Body:   "Each provider has its own limits now, and " + notSetUp(on).title + " isn't set up. To add it with the ones you had: " + said.T("`", said.Cmd("providers", slices.Concat([]string{"add", on}, adds[on])...), "`").String(),
			Target: runstatus.Target{Action: "show-app"}}})
		if err != nil {
			return err
		}
	}
	return nil
}
