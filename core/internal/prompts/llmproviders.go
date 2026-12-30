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

func listsProviders(values map[string]any, model string) error {
	written, lists := values[settings.LLMProvidersField]
	backends, former := values[formerBackends]
	effort, hasEffort := values[formerEffort]
	delete(values, formerBackends)
	delete(values, formerEffort)
	switch {
	case lists && former:
		return errors.New("it takes the place of " + Namespace + "." + formerBackends + ": keep only this one")
	case lists && (model != "" || hasEffort):
		return errors.New("each provider on the list has its own model and effort: move the file's there ({claude-code: {model: opus, effort: high}})")
	case former:
		list, err := formerList(backends, model, effort)
		values[settings.LLMProvidersField] = list
		return err
	case !lists:
		return nil
	}
	items, ok := written.([]any)
	if !ok {
		return errors.New("want a list of providers ([claude-code, codex])")
	}
	list, err := settings.LLMProvidersOf(items)
	values[settings.LLMProvidersField] = list
	return err
}

func formerList(backends any, model string, effort any) (settings.LLMProviders, error) {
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
	if list[0].Model = model; strings.HasPrefix(model, llm.AnthropicProvider+"/") || strings.HasPrefix(model, llm.OpenAIProvider+"/") {
		_, list[0].Model, _ = strings.Cut(model, "/")
	}
	if effort != nil && effort != "default" {
		list[0].Effort = fmt.Sprint(effort)
	}
	return list, nil
}
