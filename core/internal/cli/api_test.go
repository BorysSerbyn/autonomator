package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// backendStepOf is setup --json's backend step.
func backendStepOf(t *testing.T, cfg string) engine.SetupStep {
	t.Helper()
	out, err := cli(t, cfg, "setup", "--json")
	var got engine.SetupOutput
	if err != nil || json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, s := range got.Steps {
		if s.Step == engine.StepBackend {
			return s
		}
	}
	t.Fatal("no backend step")
	return engine.SetupStep{}
}

// A config written for local is api on Ollama: setup --json's backend step isn't done while the server's URL is
// unusable, its ask and commands say how to set it and the model, and there's no budget.
func TestAPISetupJSON(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Set(t, cfg, "llm.backend", "local")
	enginetest.Set(t, cfg, api.URLSetting, "localhost:11434")
	s := backendStepOf(t, cfg)
	if s.Done || s.SignIn != "" || !strings.Contains(s.Status, "Runs with api, but llm.api.url can't be used: its URL \"localhost:11434\" isn't an http(s) URL") ||
		!strings.Contains(s.Ask, "- api: A model API with your key") || !strings.Contains(s.Ask, "On api: is the model API localhost:11434") {
		t.Errorf("not a URL: %+v", s)
	}
	hasCommand := func(s engine.SetupStep, prefix string) bool {
		return slices.ContainsFunc(s.Commands, func(c string) bool { return strings.HasPrefix(c, prefix) })
	}
	for _, want := range []string{
		"autono settings set llm.backend <claude-code|api|codex|none>",
		"autono settings set llm.api.url <url>   # api only",
		"autono settings set llm.api.model <model>   # api only",
		"autono auth login api --browser   # api only: its key",
	} {
		if !hasCommand(s, want) {
			t.Errorf("no %q in %q", want, s.Commands)
		}
	}
	enginetest.Set(t, cfg, api.URLSetting, settings.OllamaURL)
	s = backendStepOf(t, cfg)
	if !s.Done || s.Status != "Runs with api, ready" || strings.Contains(s.Ask, "On api") ||
		!hasCommand(s, "autono settings set llm.api.url <url>   # api only: when the model API isn't http://localhost:11434/v1 (Ollama on this machine); any other URL") {
		t.Errorf("ready: %+v", s)
	}
	out, err := cli(t, cfg, "usage", "--json")
	var r usage.Report
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || r.Kind != usage.KindNone || r.Over {
		t.Errorf("usage on Ollama: %v\n%s", err, out)
	}
	out, _ = cli(t, cfg, "settings", "list")
	if !strings.Contains(out, "[only used with llm.backend claude-code]") || strings.Contains(out, "[only used with llm.backend api]") {
		t.Errorf("settings list on api:\n%s", out)
	}
}

// The api sign-in stores the key of the URL's protocol, under the names claude-api and local stored theirs; its former
// names (anthropic, local, openai-compat) name their protocol's key, for login and logout alike; doctor says when the
// server isn't answering.
func TestAPISignIn(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Set(t, cfg, "llm.backend", "claude-api")
	a := enginetest.Load(t, cfg)
	keys := []string{api.AnthropicKey, api.LocalKey}
	for _, k := range keys {
		_ = testSecrets.Delete(k)
	}
	t.Cleanup(func() {
		for _, k := range keys {
			_ = testSecrets.Delete(k)
		}
	})
	if s := backendStepOf(t, cfg); s.Done || s.SignIn != "api" {
		t.Errorf("no key: %+v", s)
	}

	login := func(name, key string) {
		t.Helper()
		root := NewRoot(nil)
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(&buf)
		root.SetIn(strings.NewReader(key + "\n"))
		root.SetArgs([]string{"--config", cfg, "auth", "login", name})
		if err := root.Execute(); err != nil {
			t.Fatalf("%v\n%s", err, buf.String())
		}
	}
	for name, key := range map[string]string{"api": api.AnthropicKey, "anthropic": api.AnthropicKey, "local": api.LocalKey, "openai-compat": api.LocalKey} {
		login(name, "sk-"+name)
		if got, _ := testSecrets.Get(key); got != "sk-"+name {
			t.Errorf("auth login %s stored %q under %s", name, got, key)
		}
	}
	if s := backendStepOf(t, cfg); !s.Done {
		t.Errorf("signed in: %+v", s)
	}
	if out, _ := cli(t, cfg, "auth", "status"); !strings.Contains(out, "api") {
		t.Errorf("auth status:\n%s", out)
	}
	if _, err := cli(t, cfg, "auth", "logout", "local"); err != nil {
		t.Fatal(err)
	}
	if _, err := testSecrets.Get(api.LocalKey); err == nil {
		t.Error("logout local kept its key")
	}
	if _, err := testSecrets.Get(api.AnthropicKey); err != nil {
		t.Error("logout local forgot Anthropic's key")
	}

	l, _ := net.Listen("tcp", "127.0.0.1:0")
	down := "http://" + l.Addr().String() + "/v1"
	_ = l.Close()
	enginetest.Set(t, cfg, api.URLSetting, down)
	_ = os.MkdirAll(a.Layout.Routines(), 0o700)
	_ = os.WriteFile(filepath.Join(a.Layout.Routines(), "local.prompt"), []byte("---\nmodel: local/qwen3:8b\n---\nGo. {{> memories}}\n"), 0o600)
	out, err := cli(t, cfg, "doctor")
	if err == nil || !strings.Contains(out, "it runs on qwen3:8b, but nothing answers at "+down) {
		t.Errorf("doctor: %v\n%s", err, out)
	}
}

// auth status tells a secret that can't be read (a locked Keychain or
// keyring) from one that isn't stored.
func TestAuthStatusUnreadable(t *testing.T) {
	a, err := engine.Load(filepath.Join(t.TempDir(), "config.yaml"), nil, lockedSecrets{secrets.NewMemory()})
	if err != nil {
		t.Fatal(err)
	}
	rows := authStatuses(a)
	got := map[string]AuthStatus{}
	for _, r := range rows {
		got[r.Server] = r
	}
	for _, name := range []string{"api", "claude-code"} {
		if r, ok := got[name]; !ok || r.SignedIn || !strings.Contains(r.Problem, "can't be read: the keychain is locked") {
			t.Errorf("%s: %+v (listed %v)", name, r, ok)
		}
	}
}

// lockedSecrets can't be read, like a locked Keychain or keyring.
type lockedSecrets struct{ *secrets.Memory }

func (lockedSecrets) Get(string) (string, error) { return "", errors.New("the keychain is locked") }
