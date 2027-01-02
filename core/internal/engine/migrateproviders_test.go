//go:build unix

package engine

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func providerFiles(t *testing.T, a *App) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range ok(providers.Names(a.Layout.Providers()))(t) {
		out[name] = mustRead(t, providers.Path(a.Layout.Providers(), name))
	}
	return out
}

func TestTheModelAPISetInTheConfigBecomesAProvider(t *testing.T) {
	const anthropic, local, claude = "anthropic-api-key", "local-api-key", "claude-code-oauth-token"
	const claudeFile = "description: Claude Code on your Claude subscription\n"
	for name, tc := range map[string]struct {
		config, becomes string
		on              string
		keys, moved     map[string]string
		files           map[string]string
		disabled        bool
	}{
		"nothing was set": {},
		"set while on another backend": {
			config:  "settings:\n    llm.backend: claude-code\n    llm.api.url: http://localhost:11434/v1\n    llm.api.model: qwen3:8b\n    llm.api.keep-alive: 5m\n",
			becomes: "settings: {}\n",
			on:      "claude-code",
			files:   map[string]string{"claude-code": claudeFile, "ollama": "url: http://localhost:11434/v1\nmodel: qwen3:8b\nkeep-alive: 5m\n"},
		},
		"on none": {
			config:  "settings:\n    llm.backend: none\n    llm.api.url: http://localhost:11434/v1\n",
			becomes: "settings:\n    llm.needs-provider: false\n",
			keys:    map[string]string{anthropic: "sk-ant", local: "sk-local", claude: "sk-oat"},
			moved:   map[string]string{claude: "sk-oat", api.SecretKey("anthropic", api.AnthropicURL): "sk-ant", api.SecretKey("ollama", api.OllamaURL): "sk-local"},
			files:   map[string]string{"anthropic": "url: https://api.anthropic.com\n", "claude-code": claudeFile, "ollama": "url: http://localhost:11434/v1\n"},

			disabled: true,
		},
		"on codex, with a token for Claude Code": {
			config:  "settings:\n    llm.backend: codex\n",
			becomes: "settings: {}\n",
			on:      "codex",
			keys:    map[string]string{claude: "sk-oat"},
			moved:   map[string]string{claude: "sk-oat"},
			files:   map[string]string{"claude-code": claudeFile, "codex": "description: OpenAI's Codex CLI\n"},
		},
		"on Anthropic's by default": {
			config:  "settings:\n    history.retention-days: 7\n",
			becomes: "settings:\n    history.retention-days: 7\n",
			on:      "anthropic",
			keys:    map[string]string{anthropic: "sk-ant"},
			moved:   map[string]string{api.SecretKey("anthropic", api.AnthropicURL): "sk-ant"},
			files:   map[string]string{"anthropic": "url: https://api.anthropic.com\n"},
		},
		"on a hosted server, with a key for Anthropic's too": {
			config:  "settings:\n    llm.backend: api\n    llm.api.url: https://api.deepseek.com/v1\n    llm.api.context: 4096\n",
			becomes: "settings: {}\n",
			on:      "deepseek",
			keys:    map[string]string{anthropic: "sk-ant", local: "sk-deep"},
			moved:   map[string]string{api.SecretKey("anthropic", api.AnthropicURL): "sk-ant", api.SecretKey("deepseek", "https://api.deepseek.com/v1"): "sk-deep"},
			files:   map[string]string{"anthropic": "url: https://api.anthropic.com\n", "deepseek": "url: https://api.deepseek.com/v1\ncontext: 4096\n"},
		},
		"on Anthropic's, with a key for a server that's no longer set": {
			config:  "settings:\n    llm.backend: api\n    llm.api.model: claude-sonnet-5-5\n",
			becomes: "settings: {}\n",
			on:      "anthropic",
			keys:    map[string]string{local: "sk-whose"},
			moved:   map[string]string{local: "sk-whose"},
			files:   map[string]string{"anthropic": "url: https://api.anthropic.com\nmodel: claude-sonnet-5-5\n"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := emptyApp(t)
			if tc.config != "" {
				writeFile(t, a.Layout.Config(), tc.config)
			}
			for k, v := range tc.keys {
				worked(t, a.Plugins.Secrets.Set(k, v))
			}
			writesAPromptFromBefore(t, a)
			a = asIfBefore(t, a, apiAsAProvider)
			if tc.config != "" && mustRead(t, a.Layout.Config()) != tc.becomes {
				t.Errorf("the config: %s", mustRead(t, a.Layout.Config()))
			}
			if got := providerFiles(t, a); !maps.Equal(got, tc.files) {
				t.Errorf("the files: %q", got)
			}
			for _, p := range ok(asked(a).Providers())(t) {
				if p.Enabled == tc.disabled {
					t.Errorf("%s: enabled %t", p.Name, p.Enabled)
				}
			}
			if formerlyOn(t, a) != tc.on || !a.Settings().Bool("llm.needs-provider") != tc.disabled {
				t.Errorf("on %q, needing none: %t", formerlyOn(t, a), !a.Settings().Bool("llm.needs-provider"))
			}
			for k := range tc.keys {
				if _, err := a.Plugins.Secrets.Get(k); err == nil && tc.moved[k] == "" {
					t.Errorf("%s is still stored", k)
				}
			}
			for k, v := range tc.moved {
				if got, _ := a.Plugins.Secrets.Get(k); got != v {
					t.Errorf("%s: %q", k, got)
				}
			}
			if left := a.Layout.leftUnconverted(); len(left) > 0 {
				t.Errorf("left: %q", left)
			}
		})
	}
}

type lockable struct {
	secrets.Store
	locked bool
}

func (l *lockable) Get(key string) (string, error) {
	if l.locked {
		return "", errors.New("the keychain is locked")
	}
	return l.Store.Get(key)
}

func TestAKeyThatCantBeReadIsMovedToItsProviderLater(t *testing.T) {
	a := emptyApp(t)
	const server = "https://api.deepseek.com/v1"
	writeFile(t, a.Layout.Config(), "settings:\n    llm.backend: api\n    llm.api.url: "+server+"\n    llm.api.model: deepseek-chat\n")
	worked(t, a.Plugins.Secrets.Set("local-api-key", "sk-deep"))
	keyring := &lockable{Store: a.Plugins.Secrets, locked: true}
	a.Plugins.Secrets = keyring
	writesAPromptFromBefore(t, a)
	a = asIfBefore(t, a, apiAsAProvider)
	if left := strings.Join(a.Layout.leftUnconverted(), "; "); !strings.Contains(left, "the keychain is locked") || formerlyOn(t, a) != "deepseek" {
		t.Fatalf("left %q, on %s", left, formerlyOn(t, a))
	}
	keyring.locked = false
	restarted(a)
	if got, _ := keyring.Get(api.SecretKey("deepseek", server)); got != "sk-deep" {
		t.Errorf("its key: %q", got)
	}
	if left, config := a.Layout.leftUnconverted(), mustRead(t, a.Layout.Config()); len(left) > 0 || strings.Contains(config, "llm.") || len(providerFiles(t, a)) != 1 {
		t.Errorf("left %q, %q\n%s", left, providerFiles(t, a), config)
	}
}

func TestAPromptOnAnthropicsAPIByDefaultKeepsAllItHadWhileTheKeyringIsLocked(t *testing.T) {
	a := emptyApp(t)
	writeFile(t, a.Layout.Config(), "settings:\n    llm.budget.weekly-usd: 3.5\n    history.retention-days: 7\n")
	worked(t, a.Plugins.Secrets.Set("anthropic-api-key", "sk-ant"))
	keyring := &lockable{Store: a.Plugins.Secrets, locked: true}
	a.Plugins.Secrets = keyring
	const src = "---\nmodel: claude-opus-5-5\n---\nGo."
	writeFile(t, promptPath(a.Layout, "brief", src), src)
	sets(a.graph, func(w state.Write) {
		must(t, a.graph.spending().adds(w, spend{Run: usage.Run{StartedAt: time.Now(), CostUSD: 1}, Backend: "api"}))
	})
	keeps := func(when string, a *App) {
		t.Helper()
		if got := providerFiles(t, a); !maps.Equal(got, map[string]string{"anthropic": "url: https://api.anthropic.com\nbudget-weekly-usd: 3.5\n"}) {
			t.Errorf("%s, the files: %q", when, got)
		}
		if got := a.graph.automation("brief").chosen()[settings.LLMProvidersField]; got != "anthropic model=claude-opus-5-5, claude-code, codex, apple, ollama" {
			t.Errorf("%s, it runs on: %q", when, got)
		}
		if spent := a.graph.spending().on("anthropic", time.Now().Add(-time.Hour)); len(spent) != 1 {
			t.Errorf("%s, what it spent: %v", when, spent)
		}
		if got := mustRead(t, a.Layout.Config()); got != "settings:\n    history.retention-days: 7\n" {
			t.Errorf("%s, the config: %s", when, got)
		}
	}
	a = asIfBefore(t, a, apiAsAProvider)
	keeps("locked", a)
	if left := strings.Join(a.Layout.leftUnconverted(), "; "); !strings.Contains(left, "the keychain is locked") {
		t.Errorf("locked, left: %q", left)
	}
	keyring.locked = false
	restarted(a)
	keeps("unlocked", a)
	if got, _ := keyring.Get(api.SecretKey("anthropic", api.AnthropicURL)); got != "sk-ant" || len(a.Layout.leftUnconverted()) > 0 {
		t.Errorf("unlocked, its key: %q, left %q", got, a.Layout.leftUnconverted())
	}
}

func TestAKeyringThatCantBeReadIsSaidOnlyIfTheAPIWasUsed(t *testing.T) {
	for config, left := range map[string]int{"llm.backend: codex": 0, "llm.backend: claude-code": 0, "llm.backend: none": 0, "llm.backend: api": 1, "history.retention-days: 7": 1} {
		a := testApp(t)
		writeFile(t, a.Layout.Config(), "settings:\n    "+config+"\n")
		a.Plugins.Secrets = &lockable{Store: a.Plugins.Secrets, locked: true}
		if a = asIfBefore(t, a, apiAsAProvider); len(a.Layout.leftUnconverted()) != left {
			t.Errorf("%s: left %q", config, a.Layout.leftUnconverted())
		}
	}
}

func TestApfelLeavesOllamasPort(t *testing.T) {
	config := "settings:\n    llm.backend: api\n    llm.api.url: http://localhost:11434/v1\n    llm.api.model: apple-foundationmodel\n    llm.api.app: apfel\n"
	for name, tc := range map[string]struct {
		trusted, customised bool
		url                 string
	}{
		"as it was added":    {url: api.ApfelURL},
		"trusted":            {trusted: true, url: api.ApfelURL},
		"changed by someone": {trusted: true, customised: true, url: "http://localhost:11434/v1"},
	} {
		t.Run(name, func(t *testing.T) {
			a := testApp(t)
			dir := filepath.Join(a.Layout.Apps(), "apfel")
			worked(t, os.CopyFS(dir, os.DirFS("testdata/apfel-8.10.0")))
			if tc.customised {
				writeFile(t, filepath.Join(dir, "app.yaml"), mustRead(t, filepath.Join(dir, "app.yaml"))+"# mine\n")
			}
			for _, script := range []string{"running", "start", "stop"} {
				worked(t, os.Chmod(filepath.Join(dir, script), 0o700))
			}
			a = a.reloaded(t)
			if tc.trusted {
				trusts(t, a, Apps, "apfel")
			}
			writeFile(t, a.Layout.Config(), config)
			a = asIfBefore(t, a, apiAsAProvider)
			start := string(ok(fs.ReadFile(os.DirFS(dir), "start"))(t))
			if moved := strings.Contains(start, "11535"); moved == tc.customised {
				t.Errorf("its start script: %s", start)
			}
			if got := ok(providers.ReadIn(a.Layout.Providers(), "apple"))(t).API; got.URL != tc.url || got.App != "apfel" {
				t.Errorf("its provider: %+v", got)
			}
			if v := ok(asked(a).AppView("apfel"))(t); v.Trusted != tc.trusted {
				t.Errorf("trusted: %v", v.Trusted)
			}
			if left := a.Layout.leftUnconverted(); len(left) > 0 {
				t.Errorf("left: %q", left)
			}
		})
	}
}

func TestANewFolderLeavesTheKeysOfAnotherInstallAlone(t *testing.T) {
	a := emptyApp(t)
	worked(t, a.Plugins.Secrets.Set("anthropic-api-key", "sk-ant"))
	if exists(a.Layout.Config()) {
		t.Fatal("it has a config file")
	}
	a = a.asIfEarlier(t)
	if got, _ := a.Plugins.Secrets.Get("anthropic-api-key"); got != "sk-ant" || len(providerFiles(t, a)) > 0 {
		t.Errorf("the key: %q, the providers: %q", got, providerFiles(t, a))
	}
}

func writesAPromptFromBefore(t *testing.T, a *App) {
	t.Helper()
	const src = "---\nautonomator.effort: low\n---\nGo."
	writeFile(t, promptPath(a.Layout, "from-before", src), src)
}

func formerlyOn(t *testing.T, a *App) string {
	t.Helper()
	for _, p := range a.graph.automation("from-before").definition.Load().providers() {
		if p.Effort == "low" {
			return p.Name
		}
	}
	return ""
}
