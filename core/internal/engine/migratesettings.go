package engine

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const (
	formerBackend  = "claude-api"
	formerLocal    = "local"
	formerLocalKey = "openai-compat-api-key"
	localKey       = api.LocalKey
)

var retiredSettings = map[string]string{
	"notifications.failures":     "runs.failure-notifications",
	"plugins.open-apps":          "apps.keep-open",
	"notifications.on-click":     "",
	"llm.openai-compat.base-url": "",
	"llm.local.url":              "",
	"llm.local.model":            "",
	"llm.local.keep-alive":       "",
}

var localSettings = map[string]string{
	"llm.local.url":              api.URLSetting,
	"llm.openai-compat.base-url": api.URLSetting,
	"llm.local.model":            api.ModelSetting,
	"llm.local.keep-alive":       api.KeepAliveSetting,
}

const formerStreamSettings = formerStream + "s."

func migrateSettings(a *App, _ secrets.Store) error {
	raw, err := os.ReadFile(a.Layout.Config())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var f struct {
		Settings map[string]any `yaml:"settings"`
	}
	if yaml.Unmarshal(raw, &f) != nil || !formerSettings(f.Settings) {
		return nil
	}
	return yamlfile.EditSection(a.Layout.Config(), "settings", func(s *yaml.Node) error {
		backend := yamlfile.Get(s, "llm.backend")
		if backend != nil && backend.Value == formerLocal {
			for from, to := range localSettings {
				moveSetting(s, from, to)
			}
			if yamlfile.Get(s, api.URLSetting) == nil {
				yamlfile.Set(s, api.URLSetting, &yaml.Node{Kind: yaml.ScalarNode, Value: settings.OllamaURL})
			}
		}
		if backend != nil && (backend.Value == formerLocal || backend.Value == formerBackend) {
			yamlfile.Set(s, "llm.backend", &yaml.Node{Kind: yaml.ScalarNode, Value: api.APIBackend})
		}
		for from, to := range retiredSettings {
			moveSetting(s, from, to)
		}
		for i := 0; i+1 < len(s.Content); i += 2 {
			if rest, ok := strings.CutPrefix(s.Content[i].Value, formerStreamSettings); ok {
				moveSetting(s, s.Content[i].Value, "streams."+rest)
				i -= 2
			}
		}
		return nil
	})
}

func formerSettings(m map[string]any) bool {
	if b := m["llm.backend"]; b == formerLocal || b == formerBackend {
		return true
	}
	for key := range m {
		if _, ok := retiredSettings[key]; ok || strings.HasPrefix(key, formerStreamSettings) {
			return true
		}
	}
	return false
}

func dropSettings(path string, drop func(key string) bool) error {
	saved, err := (settings.Store{Path: path}).Saved()
	if err != nil || !slices.ContainsFunc(slices.Collect(maps.Keys(saved)), drop) {
		return err
	}
	return yamlfile.EditSection(path, "settings", func(s *yaml.Node) error {
		for key := range saved {
			if drop(key) {
				yamlfile.Delete(s, key)
			}
		}
		return nil
	})
}

func moveSetting(s *yaml.Node, from, to string) {
	v := yamlfile.Get(s, from)
	if v == nil {
		return
	}
	yamlfile.Delete(s, from)
	if to != "" && yamlfile.Get(s, to) == nil {
		yamlfile.Set(s, to, v)
	}
}
