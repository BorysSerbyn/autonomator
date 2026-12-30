package prompts

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const (
	formerBackends = "backends"
	formerEffort   = "effort"
)

var formerFields = []string{formerBackends, formerEffort}

func listsProviders(values map[string]any, model string) (unlisted settings.LLMProvider, err error) {
	written, lists := values[settings.LLMProvidersField]
	backends, former := values[formerBackends]
	effort, hasEffort := values[formerEffort]
	delete(values, formerBackends)
	delete(values, formerEffort)
	switch {
	case lists && former:
		return unlisted, errors.New("it takes the place of " + Namespace + "." + formerBackends + ": keep only this one")
	case lists && (model != "" || hasEffort):
		return unlisted, errors.New("each provider on the list has its own model and effort: move the file's there ({claude-code: {model: opus, effort: high}})")
	case former:
		list, err := formerList(backends, formerly(model, effort))
		values[settings.LLMProvidersField] = list
		return unlisted, err
	case !lists:
		return formerly(model, effort), nil
	}
	items, ok := written.([]any)
	if !ok {
		return unlisted, errors.New("want a list of providers ([claude-code, codex])")
	}
	list, err := settings.LLMProvidersOf(items)
	values[settings.LLMProvidersField] = list
	return unlisted, err
}

func formerly(model string, effort any) (gives settings.LLMProvider) {
	if gives.Model = model; strings.HasPrefix(model, llm.AnthropicProvider+"/") || strings.HasPrefix(model, llm.OpenAIProvider+"/") {
		_, gives.Model, _ = strings.Cut(model, "/")
	}
	if effort != nil && effort != "default" {
		gives.Effort = fmt.Sprint(effort)
	}
	return gives
}

func formerList(backends any, gives settings.LLMProvider) (settings.LLMProviders, error) {
	items, _ := backends.([]any)
	var names []any
	for _, item := range items {
		if item == settings.ModelAPI {
			for _, name := range api.KnownNames {
				names = append(names, name)
			}
		} else {
			names = append(names, item)
		}
	}
	list, err := settings.LLMProvidersOf(names)
	if err != nil {
		return nil, fmt.Errorf("from %s.%s: %w", Namespace, formerBackends, err)
	}
	list[0].Model, list[0].Effort = gives.Model, gives.Effort
	return list, nil
}
