package engine

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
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
	formerDefault      = "llm.backend"
	formerAPIURL       = config.FormerAPISettings + "url"
	formerAPIModel     = config.FormerAPISettings + "model"
	formerAPIContext   = config.FormerAPISettings + "context"
	formerAPIApp       = config.FormerAPISettings + "app"
	formerAPIKeepAlive = config.FormerAPISettings + "keep-alive"
	formerAnthropicURL = "https://api.anthropic.com"
	formerOllamaURL    = "http://localhost:11434/v1"
	formerAnthropicKey = "anthropic-api-key"
	formerOpenAIKey    = "local-api-key"
	formerAppleServer  = "apfel"
	formerClaudeToken  = "claude-code-oauth-token"
)

var formerAPIFields = map[string]string{formerAPIURL: "url", formerAPIModel: "model", formerAPIContext: "context", formerAPIApp: "app", formerAPIKeepAlive: "keep-alive"}

var formerAPILine = regexp.MustCompile(`(?m)^[ \t]*["']?llm\.(?:api\.|backend["']?[ \t]*:[ \t]*["']?\w)`)

type formerInstall struct {
	*App
	secrets  secrets.Store
	runsNone bool
}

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
	backend := settings.Setting{}.Text(saved[formerDefault])
	was := formerInstall{App: a, secrets: s, runsNone: backend == formerNone || backend == "" && saved[settings.NeedsProvider] == false}
	if unread != nil && !given && (was.runsNone || backend == formerClaudeCode || backend == formerCodex) {
		logf("a key for %s, if this install has one, is left where it was, as it can't be read: %v", formerAnthropicURL, unread)
		unread = nil
	}
	if err := was.keepsAgents(backend); err != nil {
		return leftAsIs(err)
	}
	inUse := !was.runsNone && (backend == formerAPI || backend == "" && (given || hasKey || unread != nil))
	moved := backend == "" && was.connectedTo(fields["url"]) != ""
	var name string
	if given || inUse {
		if name, err = was.keepsConnection(fields); err != nil {
			return leftAsIs(fmt.Errorf("the config's %s*: %w", config.FormerAPISettings, err))
		}
	}
	var left error
	anthropic := fields
	if api.Protocol(fields["url"]) != api.AnthropicProtocol {
		anthropic = map[string]string{"url": formerAnthropicURL}
		left = was.keepsKey(formerOpenAIKey, fields)
	}
	if hasKey {
		left = errors.Join(left, was.keepsKey(formerAnthropicKey, anthropic))
	}
	if unread != nil {
		left = errors.Join(left, fmt.Errorf("the key of %s: %w", formerAnthropicURL, unread))
	}
	if !inUse && !given && !was.runsNone {
		return leftAsIs(left)
	}
	return errors.Join(leftAsIs(left), yamlfile.EditSection(l.Config(), "settings", func(section *yaml.Node) error {
		switch {
		case inUse && !moved:
			yamlfile.Set(section, formerDefault, &yaml.Node{Kind: yaml.ScalarNode, Value: name})
		case was.runsNone:
			yamlfile.Delete(section, formerDefault)
			yamlfile.Set(section, settings.NeedsProvider, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		}
		for key := range formerAPIFields {
			if left == nil || key != formerAPIURL {
				yamlfile.Delete(section, key)
			}
		}
		return nil
	}))
}

func storedIn(s secrets.Store, key string) (stored bool, err error) {
	if s == nil {
		return false, nil
	}
	_, stored, err = secrets.Lookup(s, key)
	return stored, err
}

func (was formerInstall) keepsKey(former string, of map[string]string) error {
	stored, err := storedIn(was.secrets, former)
	if err == nil && stored {
		var name string
		if name, err = was.keepsConnection(of); err == nil {
			err = replaceSecret(was.secrets, former, api.SecretKey(name, of["url"]))
		}
	}
	if err != nil {
		return fmt.Errorf("the key of %s: %w", of["url"], err)
	}
	return nil
}

func (was formerInstall) keepsAgents(backend string) error {
	signedIn, _ := storedIn(was.secrets, formerClaudeToken)
	for name, had := range map[string]bool{formerClaudeCode: signedIn || backend == formerClaudeCode, formerCodex: backend == formerCodex} {
		if !had || exists(providers.Path(was.Layout.Providers(), name)) {
			continue
		}
		if err := was.adds(name, nil); err != nil {
			return fmt.Errorf("the provider %s: %w", name, err)
		}
	}
	return nil
}

func (was formerInstall) keepsConnection(fields map[string]string) (name string, err error) {
	l := was.Layout
	there, err := providers.Names(l.Providers())
	if err != nil {
		return "", err
	}
	if name := was.connectedTo(fields["url"]); name != "" {
		return name, nil
	}
	base := providers.NameFor(fields["url"])
	if fields["app"] == formerAppleServer {
		base = api.Apple
	}
	name = providers.Free(base, func(name string) bool { return slices.Contains(there, name) || l.signsInAs(name) })
	return name, was.adds(name, fields)
}

func (was formerInstall) connectedTo(url string) (name string) {
	there, _ := providers.Names(was.Layout.Providers())
	for _, name := range there {
		if d, err := providers.ReadIn(was.Layout.Providers(), name); err == nil && d.API.URL == url {
			return name
		}
	}
	return ""
}

func (was formerInstall) adds(name string, fields map[string]string) error {
	l := was.Layout
	if was.runsNone {
		if was.graph != nil {
			return errWaitsForStart
		}
		if err := atomicfile.WriteJSON(l.StateOf(providerKey+name), map[string]any{"paused": struct{}{}}); err != nil {
			return err
		}
	}
	return providers.Write(l.Providers(), name, fields)
}

func (l Layout) signsInAs(name string) bool {
	return slices.ContainsFunc(stores, func(s Store) bool {
		names, _ := s.names(l)
		return slices.Contains(names, name)
	})
}
