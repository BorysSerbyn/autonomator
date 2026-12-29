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
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const (
	formerAPI          = "api"
	formerClaudeCode   = "claude-code"
	formerCodex        = "codex"
	formerNone         = "none"
	formerAPISettings  = "llm.api."
	formerAPIURL       = formerAPISettings + "url"
	formerAPIModel     = formerAPISettings + "model"
	formerAPIContext   = formerAPISettings + "context"
	formerAPIApp       = formerAPISettings + "app"
	formerAPIKeepAlive = formerAPISettings + "keep-alive"
	formerAnthropicURL = "https://api.anthropic.com"
	formerOllamaURL    = "http://localhost:11434/v1"
	formerAnthropicKey = "anthropic-api-key"
	formerOpenAIKey    = "local-api-key"
	formerAppleServer  = "apfel"
)

var formerAPIFields = map[string]string{formerAPIURL: "url", formerAPIModel: "model", formerAPIContext: "context", formerAPIApp: "app", formerAPIKeepAlive: "keep-alive"}

var formerAPILine = regexp.MustCompile(`(?m)^[ \t]*["']?llm\.(?:api\.|backend["']?[ \t]*:[ \t]*["']?\w)`)

func apiAsAProvider(a *App, s secrets.Store) error {
	l := a.Layout
	if !exists(l.Config()) && !exists(l.Migrated()) {
		return nil
	}
	hasKey, unread := storedIn(s, formerAnthropicKey)
	saved, err := (settings.Store{Path: l.Config()}).Saved()
	if err != nil {
		if raw, _ := os.ReadFile(l.Config()); !hasKey && !formerAPILine.Match(raw) {
			return nil
		}
		return leftAsIs(fmt.Errorf("the model API, which the config file sets: %w", err))
	}
	fields := map[string]string{"url": formerAnthropicURL}
	given := false
	for key, field := range formerAPIFields {
		if v, there := saved[key]; there {
			fields[field], given = settings.Setting{}.Text(v), true
		}
	}
	backend := settings.Setting{}.Text(saved[settings.BackendSetting])
	switch backend {
	case formerNone:
		return a.runsNoPrompts(given)
	case formerClaudeCode, formerCodex:
		if err := l.keepsAgent(backend); err != nil {
			return leftAsIs(err)
		}
	}
	inUse := backend == formerAPI || backend == "" && (given || hasKey)
	var name string
	if given || inUse {
		if name, err = l.keepsConnection(fields); err != nil {
			return leftAsIs(fmt.Errorf("the config's %s*: %w", formerAPISettings, err))
		}
	}
	var left error
	anthropic := fields
	if api.Protocol(fields["url"]) != api.AnthropicProtocol {
		anthropic = map[string]string{"url": formerAnthropicURL}
		left = l.keepsKey(s, formerOpenAIKey, fields)
	}
	if hasKey {
		left = errors.Join(left, l.keepsKey(s, formerAnthropicKey, anthropic))
	}
	if unread != nil {
		left = errors.Join(left, fmt.Errorf("the key of %s: %w", formerAnthropicURL, unread))
	}
	if !inUse && !given {
		return leftAsIs(left)
	}
	return errors.Join(leftAsIs(left), yamlfile.EditSection(l.Config(), "settings", func(section *yaml.Node) error {
		if inUse {
			yamlfile.Set(section, settings.BackendSetting, &yaml.Node{Kind: yaml.ScalarNode, Value: name})
		}
		for key := range formerAPIFields {
			if left == nil || key != formerAPIURL {
				yamlfile.Delete(section, key)
			}
		}
		return nil
	}))
}

func (a *App) runsNoPrompts(apiSet bool) error {
	if apiSet {
		logf("%s was %s, so what the config file sets in %s* for a model API is dropped", settings.BackendSetting, formerNone, formerAPISettings)
	}
	return yamlfile.EditSection(a.Layout.Config(), "settings", func(section *yaml.Node) error {
		for _, key := range append(slices.Collect(maps.Keys(formerAPIFields)), settings.BackendSetting) {
			yamlfile.Delete(section, key)
		}
		yamlfile.Set(section, settings.NeedsProvider, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		return nil
	})
}

func storedIn(s secrets.Store, key string) (stored bool, err error) {
	if s == nil {
		return false, nil
	}
	_, stored, err = secrets.Lookup(s, key)
	return stored, err
}

func (l Layout) keepsKey(s secrets.Store, former string, of map[string]string) error {
	stored, err := storedIn(s, former)
	if err == nil && stored {
		var name string
		if name, err = l.keepsConnection(of); err == nil {
			err = replaceSecret(s, former, api.SecretKey(name, of["url"]))
		}
	}
	if err != nil {
		return fmt.Errorf("the key of %s: %w", of["url"], err)
	}
	return nil
}

func (l Layout) keepsAgent(name string) error {
	if exists(providers.Path(l.Providers(), name)) {
		return nil
	}
	return providers.Write(l.Providers(), name, nil)
}

func (l Layout) keepsConnection(fields map[string]string) (name string, err error) {
	dir := l.Providers()
	there, err := providers.Names(dir)
	if err != nil {
		return "", err
	}
	for _, name := range there {
		if d, err := providers.ReadIn(dir, name); err == nil && d.API.URL == fields["url"] {
			return name, nil
		}
	}
	base := providers.NameFor(fields["url"])
	if fields["app"] == formerAppleServer {
		base = "apple"
	}
	name = providers.Free(base, func(name string) bool { return slices.Contains(there, name) || l.signsInAs(name) })
	return name, providers.Write(dir, name, fields)
}

func (l Layout) signsInAs(name string) bool {
	return slices.ContainsFunc(stores, func(s Store) bool {
		names, _ := s.names(l)
		return slices.Contains(names, name)
	})
}
