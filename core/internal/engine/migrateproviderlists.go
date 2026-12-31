package engine

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const formerEffort = "effort"

var givenToEveryPrompt = append([]string{formerClaudeCode, formerCodex}, prompts.FormerAPIs...)

type formerPrompt struct {
	Model    string   `yaml:"model"`
	Effort   string   `yaml:"autonomator.effort"`
	Backends []string `yaml:"autonomator.backends"`
	Lists    any      `yaml:"autonomator.llmProviders"`
}

func eachPromptListsItsProviders(a *App, _ secrets.Store) error {
	if err := a.Layout.sees(Hooks); err != nil {
		return err
	}
	l := a.Layout
	saved, unread := (settings.Store{Path: l.Config()}).Saved()
	if raw, _ := os.ReadFile(l.Config()); unread != nil && formerAPILine.Match(raw) {
		return leftAsIs(fmt.Errorf("the provider prompts run on, which the config file sets: %w", unread))
	}
	names, err := Hooks.names(l)
	switch {
	case err != nil:
		return err
	case len(names) == 0 && l.hadSome(Hooks):
		return leftAsIs(fmt.Errorf("the providers prompts run on: the folder %s is empty, and it had some. If you didn't delete them, put them back", l.Automations()))
	}
	setUp, err := providers.Names(l.Providers())
	if err != nil {
		return err
	}
	on := settings.LLMProvider{Name: settings.Setting{}.Text(saved[formerDefault])}
	of, _ := providers.ReadIn(l.Providers(), on.Name)
	var left []error
	for _, name := range names {
		path := automations.PromptPath(l.Automations(), name)
		if automations.Path(l.Automations(), name) != path {
			continue
		}
		was, err := formerPromptIn(path)
		if err != nil {
			left = append(left, leftAsIs(fmt.Errorf("the providers of %s: %w", name, err)))
			continue
		}
		if was.Lists != nil {
			continue
		}
		if a.graph != nil {
			return leftAsIs(errWaitsForStart)
		}
		if err := giveState(l, name, "settings", func(had map[string]string) map[string]string {
			return was.listing(had, slices.Concat([]string{on.Name}, givenToEveryPrompt, setUp), on, of.API)
		}); err != nil {
			return err
		}
	}
	if len(left) > 0 || unread != nil {
		return errors.Join(left...)
	}
	return leftAsIs(dropSettings(l.Config(), func(key string) bool { return key == formerDefault }))
}

func formerPromptIn(path string) (was formerPrompt, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return was, err
	}
	_, rest, _ := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), "---\n")
	head, _, _ := strings.Cut(rest, "\n---")
	return was, yaml.Unmarshal([]byte(head), &was)
}

func (was formerPrompt) listing(had map[string]string, names []string, on settings.LLMProvider, to api.Connection) map[string]string {
	if had == nil {
		had = map[string]string{}
	}
	effort := cmp.Or(had[formerEffort], was.Effort)
	delete(had, formerEffort)
	if had[settings.LLMProvidersField] != "" {
		return had
	}
	if on.Model = was.runningOn(on.Name, to); effort != "default" {
		on.Effort = effort
	}
	var list settings.LLMProviders
	for i, name := range names {
		switch {
		case name == "" || slices.Index(names, name) < i || len(was.Backends) > 0 && !slices.Contains(was.Backends, formerBackendOf(name)):
		case name == on.Name:
			list = append(list, on)
		default:
			list = append(list, settings.LLMProvider{Name: name})
		}
	}
	if len(list) > 0 {
		had[settings.LLMProvidersField] = list.String()
	}
	return had
}

func formerBackendOf(provider string) string {
	if provider == formerClaudeCode || provider == formerCodex {
		return provider
	}
	return formerAPI
}

func (was formerPrompt) runningOn(provider string, to api.Connection) string {
	if formerBackendOf(provider) != formerAPI {
		return was.Model
	}
	prefix, id, prefixed := strings.Cut(was.Model, "/")
	speaks := llm.OpenAIProvider
	if api.Protocol(to.URL) == api.AnthropicProtocol {
		speaks = llm.AnthropicProvider
	}
	switch {
	case prefixed && prefix == speaks:
		return id
	case prefixed || to.Model != "":
		return ""
	}
	return was.Model
}
