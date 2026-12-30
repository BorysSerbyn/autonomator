package engine

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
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
	left := []error{err}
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
		}
	}
	if err := errors.Join(left...); err != nil {
		return leftAsIs(err)
	}
	return yamlfile.EditSection(l.Config(), "settings", func(section *yaml.Node) error {
		for key := range formerLimits {
			yamlfile.Delete(section, key)
		}
		return nil
	})
}
