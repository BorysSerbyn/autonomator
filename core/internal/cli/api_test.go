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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func setupAbout(t *testing.T, cfg, text string) *views.SetupProblem {
	t.Helper()
	for _, p := range cliJSON[views.SetupOutput](t, cfg, "setup").Problems {
		if strings.Contains(p.Text, text) {
			return &p
		}
	}
	return nil
}

func backendSetup(t *testing.T, cfg string) *views.SetupProblem {
	t.Helper()
	for _, p := range cliJSON[views.SetupOutput](t, cfg, "setup").Problems {
		if slices.ContainsFunc(p.Actions, func(a views.Action) bool { return a.Setting == "llm.backend" }) {
			return &p
		}
	}
	return nil
}

func hasAction(p *views.SetupProblem, name string, command ...string) bool {
	return p != nil && slices.ContainsFunc(p.Actions, func(a views.Action) bool {
		return a.Name == name && (len(command) == 0 || slices.Equal(a.Command, command))
	})
}

func TestAPISetupJSON(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	enginetest.Set(t, cfg, "llm.backend", "api")
	enginetest.Set(t, cfg, api.URLSetting, "localhost:11434")
	if p := backendSetup(t, cfg); p == nil || !strings.Contains(p.Text, "its URL \"localhost:11434\" isn't an http(s) URL") ||
		!slices.ContainsFunc(p.Actions, func(a views.Action) bool { return a.Setting == api.ModelSetting }) {
		t.Errorf("not a URL: %+v", p)
	}
	enginetest.Set(t, cfg, api.URLSetting, settings.OllamaURL)
	if p := backendSetup(t, cfg); p != nil {
		t.Errorf("ready: %+v", p)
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
	if p := backendSetup(t, cfg); !hasAction(p, "sign-in", "auth", "login", "api") {
		t.Errorf("no key: %+v", p)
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
	if p := backendSetup(t, cfg); p != nil {
		t.Errorf("signed in: %+v", p)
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
	a := enginetest.Load(t, cfg)
	enginetest.WritePrompt(t, a.Layout.Automations(), "local", "---\nmodel: openai/qwen3:8b\n---\nGo. {{> memories}}\n")
	enginetest.FilesChanged(t, a)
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
		if r, ok := got[name]; !ok || !r.SignedIn || r.Actions.Has("sign-in") || !strings.Contains(r.Unreadable, "can't be read: the keychain is locked") {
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
	if p := backendSetup(t, cfg); p == nil || !strings.Contains(p.Text, "Codex isn't installed") || setupAbout(t, cfg, "usage") != nil {
		t.Errorf("setup on codex: %+v", cliJSON[views.SetupOutput](t, cfg, "setup"))
	}
	if out, _ := cli(t, cfg, "usage"); !strings.Contains(out, "No usage limit") {
		t.Errorf("usage: %s", out)
	}
	cliFails(t, cfg, "codex login", "auth", "login", "codex")
}
