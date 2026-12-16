package cli

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func setupStep(t *testing.T, cfg, step, subject string) views.SetupStep {
	t.Helper()
	for _, s := range cliJSON[views.SetupOutput](t, cfg, "setup").Steps {
		if s.Step == step && s.Subject == subject {
			return s
		}
	}
	return views.SetupStep{}
}

func TestAPISetupJSON(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	enginetest.Set(t, cfg, "llm.backend", "api")
	enginetest.Set(t, cfg, api.URLSetting, "localhost:11434")
	if s := setupStep(t, cfg, engine.StepBackend, ""); s.Done || !strings.Contains(s.Status, "its URL \"localhost:11434\" isn't an http(s) URL") ||
		!slices.ContainsFunc(s.Commands, func(c string) bool { return strings.HasPrefix(c, "autono settings set llm.api.model <model>") }) {
		t.Errorf("not a URL: %+v", s)
	}
	enginetest.Set(t, cfg, api.URLSetting, settings.OllamaURL)
	if s := setupStep(t, cfg, engine.StepBackend, ""); !s.Done || s.Status != "Runs with api, ready" {
		t.Errorf("ready: %+v", s)
	}
}

func TestAPISignIn(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Set(t, cfg, "llm.backend", "api")
	keys := []string{api.AnthropicKey, api.LocalKey}
	forget := func() {
		for _, k := range keys {
			_ = testSecrets.Delete(k)
		}
	}
	forget()
	t.Cleanup(forget)
	enginetest.Daemon(t, cfg)
	if s := setupStep(t, cfg, engine.StepBackend, ""); s.Done || s.SignIn != "api" {
		t.Errorf("no key: %+v", s)
	}
	for _, on := range []struct{ url, key string }{{api.AnthropicURL, api.AnthropicKey}, {settings.OllamaURL, api.LocalKey}} {
		url, key := on.url, on.key
		enginetest.Set(t, cfg, api.URLSetting, url)
		if out, err := cliIn(t, cfg, "sk-"+key+"\n", "auth", "login", "api"); err != nil || strings.Contains(out, "sk-"+key) {
			t.Fatalf("%v\n%s", err, out)
		}
		if got, _ := testSecrets.Get(key); got != "sk-"+key {
			t.Errorf("auth login api on %q stored %q under %s", url, got, key)
		}
	}
	if s := setupStep(t, cfg, engine.StepBackend, ""); !s.Done {
		t.Errorf("signed in: %+v", s)
	}
	if out, _ := cli(t, cfg, "auth", "status"); !strings.Contains(out, "api") || strings.Contains(out, "sk-") {
		t.Errorf("auth status:\n%s", out)
	}
	mustCLI(t, cfg, "auth", "logout", "api")
	if _, err := testSecrets.Get(api.LocalKey); err == nil {
		t.Error("logout on another API kept its key")
	}
	if _, err := testSecrets.Get(api.AnthropicKey); err != nil {
		t.Error("logout on another API forgot Anthropic's key")
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	down := "http://" + l.Addr().String() + "/v1"
	_ = l.Close()
	enginetest.Set(t, cfg, api.URLSetting, down)
	enginetest.WritePrompt(t, enginetest.Load(t, cfg).Layout.Automations(), "local", "---\nmodel: openai/qwen3:8b\n---\nGo. {{> memories}}\n")
	cliFails(t, cfg, "it runs on qwen3:8b, but nothing answers at "+down, "automations", "check", "local")
}

func TestAuthStatusUnreadable(t *testing.T) {
	locked := lockedSecrets{secrets.NewMemory()}
	swap(t, &secretStore, func(string) secrets.Store { return locked })
	swap(t, &enginetest.Secrets, secrets.Store(locked))
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	got := map[string]views.SignInView{}
	for _, r := range cliJSON[[]views.SignInView](t, cfg, "auth", "status") {
		got[r.Name] = r
	}
	for _, name := range []string{"api", "claude-code"} {
		if r, ok := got[name]; !ok || r.SignedIn || !strings.Contains(r.Problem, "can't be read: the keychain is locked") {
			t.Errorf("%s: %+v (listed %v)", name, r, ok)
		}
	}
}

type lockedSecrets struct{ *secrets.Memory }

func (lockedSecrets) Get(string) (string, error) { return "", errors.New("the keychain is locked") }

func TestCodexBackend(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Set(t, cfg, "llm.backend", "codex")
	a := enginetest.Load(t, cfg)
	t.Setenv("PATH", t.TempDir())
	_ = os.WriteFile(a.Layout.LoginPath(), []byte(t.TempDir()), 0o600)
	enginetest.Daemon(t, cfg)
	for _, s := range cliJSON[views.SetupOutput](t, cfg, "setup").Steps {
		if s.Step == engine.StepBackend && (s.Done || !strings.Contains(s.Status, "Codex isn't installed")) || s.Step == engine.StepUsage {
			t.Errorf("setup on codex: %+v", s)
		}
	}
	if out, _ := cli(t, cfg, "usage"); !strings.Contains(out, "No usage limit") {
		t.Errorf("usage: %s", out)
	}
	cliFails(t, cfg, "codex login", "auth", "login", "codex")
}
