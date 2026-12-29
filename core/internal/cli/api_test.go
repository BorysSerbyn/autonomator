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
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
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
	enginetest.RunOn(t, cfg, "mine", map[string]string{"url": "localhost:11434"})
	if p := setupAbout(t, cfg, "its URL \"localhost:11434\" isn't an http(s) URL"); p == nil ||
		!slices.ContainsFunc(p.Actions, func(a views.Action) bool { return a.Setting == "providers.mine.url" }) {
		t.Errorf("not a URL: %+v", cliJSON[views.SetupOutput](t, cfg, "setup"))
	}
	mustCLI(t, cfg, "settings", "set", "providers.mine.url", api.OllamaURL)
	if s := cliJSON[views.SetupOutput](t, cfg, "setup"); len(s.Problems) > 0 {
		t.Errorf("ready: %+v", s)
	}
}

func TestEachProviderSignsInWithItsOwnKey(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	servers := map[string]string{"anthropic": api.AnthropicURL, "ollama": api.OllamaURL, "hosted": "https://api.example.com/v1"}
	for _, name := range []string{"anthropic", "ollama", "hosted"} {
		mustCLI(t, cfg, "providers", "add", name, servers[name])
		t.Cleanup(func() { _ = testSecrets.Delete(api.SecretKey(name, servers[name])) })
	}
	mustCLI(t, cfg, "settings", "set", "llm.backend", "anthropic")
	if p := setupAbout(t, cfg, "API key"); !hasAction(p, "sign-in", "auth", "login", "anthropic") {
		t.Errorf("no key: %+v", p)
	}
	stored := func(name, url string) string {
		got, _ := testSecrets.Get(api.SecretKey(name, url))
		return got
	}
	for name, url := range servers {
		if out, err := cliIn(t, cfg, "sk-"+name+"\n", "auth", "login", name); err != nil || strings.Contains(out, "sk-"+name) {
			t.Fatalf("%v\n%s", err, out)
		}
		if got := stored(name, url); got != "sk-"+name {
			t.Errorf("auth login %s stored %q", name, got)
		}
	}
	if p := setupAbout(t, cfg, "API key"); p != nil {
		t.Errorf("signed in: %+v", p)
	}
	if out, _ := cli(t, cfg, "auth", "status"); !strings.Contains(out, "hosted") || strings.Contains(out, "sk-") {
		t.Errorf("auth status:\n%s", out)
	}
	mustCLI(t, cfg, "auth", "logout", "ollama")
	if stored("ollama", servers["ollama"]) != "" || stored("hosted", servers["hosted"]) != "sk-hosted" || stored("anthropic", servers["anthropic"]) != "sk-anthropic" {
		t.Error("logging out of one provider touched another's key")
	}
	cliFails(t, cfg, "isn't an http(s) URL", "settings", "set", "providers.hosted.url", "htp:/typo")
	cliFails(t, cfg, "hosted needs a URL", "settings", "reset", "providers.hosted.url")
	if got, _ := cli(t, cfg, "settings", "get", "providers.hosted.url"); !strings.Contains(got, servers["hosted"]) || stored("hosted", servers["hosted"]) != "sk-hosted" {
		t.Errorf("a URL that can't work was taken, or the key deleted: %s", got)
	}
	mustCLI(t, cfg, "settings", "set", "providers.hosted.url", "https://elsewhere.example.com/v1")
	if stored("hosted", servers["hosted"]) != "" || stored("hosted", "https://elsewhere.example.com/v1") != "" {
		t.Error("a provider that moved to another server kept its key, or took it along")
	}
	mustCLI(t, cfg, "settings", "set", "llm.backend", "ollama")
	mustCLI(t, cfg, "providers", "remove", "anthropic")
	if stored("anthropic", servers["anthropic"]) != "" {
		t.Error("a provider that's removed left its key")
	}
	byHand := func(text string) {
		t.Helper()
		a := enginetest.Load(t, cfg)
		must(t, os.WriteFile(providers.Path(a.Layout.Providers(), "edited"), []byte(text), 0o600))
		enginetest.FilesChanged(t, a)
	}
	const first, second = "https://first.example.com/v1", "https://second.example.com/v1"
	for what, removed := range map[string]func(){
		"moved by hand, then removed":  func() { byHand("url: " + second + "\n"); mustCLI(t, cfg, "providers", "remove", "edited") },
		"broken by hand, then removed": func() { byHand("url: [\n"); mustCLI(t, cfg, "providers", "remove", "edited") },
		"broken by hand, then replaced": func() {
			byHand("url: [\n")
			mustCLI(t, cfg, "providers", "add", "edited", second, "--replace")
			mustCLI(t, cfg, "providers", "remove", "edited")
		},
	} {
		mustCLI(t, cfg, "providers", "add", "edited", first)
		if out, err := cliIn(t, cfg, "sk-first\n", "auth", "login", "edited"); err != nil || stored("edited", first) != "sk-first" {
			t.Fatalf("%v\n%s", err, out)
		}
		if removed(); stored("edited", first) != "" {
			t.Errorf("%s: it left its key", what)
		}
	}

	l, _ := net.Listen("tcp", "127.0.0.1:0")
	down := "http://" + l.Addr().String() + "/v1"
	_ = l.Close()
	mustCLI(t, cfg, "settings", "set", "providers.ollama.url", down)
	a := enginetest.Load(t, cfg)
	enginetest.WritePrompt(t, a.Layout.Automations(), "local", "---\nmodel: openai/qwen3:8b\n---\nGo. {{> memories}}\n")
	enginetest.FilesChanged(t, a)
	cliFails(t, cfg, "it runs on qwen3:8b, but nothing answers at "+down, "automations", "check", "local")
}

func TestProviders(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	stop := enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "providers", "add", "desk", "http://localhost:1/v1", "--model", "qwen3:8b", "--context", "4096")
	cliFails(t, cfg, "desk", "providers", "add", "desk", "http://localhost:2/v1")
	cliFails(t, cfg, "isn't an http(s) URL", "providers", "add", "other", "localhost:2")
	cliFails(t, cfg, "codex has no \"url\"", "providers", "add", "codex", "http://localhost:2/v1")
	cliFails(t, cfg, "can't be named api", "providers", "add", "api", "http://localhost:2/v1")
	mustCLI(t, cfg, "settings", "set", "llm.backend", "desk")
	mustCLI(t, cfg, "settings", "set", "providers.desk.model", "llama3.2:3b")
	rows := cliJSON[[]views.ProviderView](t, cfg, "providers", "list")
	if len(rows) != 1 || rows[0].Name != "desk" || !rows[0].InUse || rows[0].URL != "http://localhost:1/v1" || rows[0].Model != "llama3.2:3b" || rows[0].Context != 4096 {
		t.Fatalf("%+v", rows)
	}
	cliFails(t, cfg, "desk", "providers", "remove", "desk")
	cliFails(t, cfg, "want one of claude-code, desk, ", "settings", "set", "llm.backend", "nothere")
	mustCLI(t, cfg, "providers", "disable", "desk")
	if rows := cliJSON[[]views.ProviderView](t, cfg, "providers", "list"); rows[0].Enabled {
		t.Fatalf("disabled: %+v", rows)
	}
	a := enginetest.Load(t, cfg)
	enginetest.WritePrompt(t, a.Layout.Automations(), "r", "---\nautonomator.schedule: \"0 0 1 1 *\"\n---\nGo. {{> memories}}\n")
	enginetest.FilesChanged(t, a)
	cliSays(t, cfg, "providers enable desk", "automations", "show", "r")
	stop()
	enginetest.Daemon(t, cfg)
	if rows := cliJSON[[]views.ProviderView](t, cfg, "providers", "list"); rows[0].Enabled {
		t.Fatalf("a restart enabled it: %+v", rows)
	}
	mustCLI(t, cfg, "providers", "enable", "desk")
	if out := mustCLI(t, cfg, "automations", "show", "r"); strings.Contains(out, "disabled") {
		t.Errorf("enabled again: %s", out)
	}
	mustCLI(t, cfg, "settings", "set", "llm.backend", "claude-code")
	mustCLI(t, cfg, "providers", "disable", "desk")
	mustCLI(t, cfg, "providers", "remove", "desk")
	mustCLI(t, cfg, "providers", "add", "desk", "http://localhost:1/v1")
	if rows := cliJSON[[]views.ProviderView](t, cfg, "providers", "list"); !rows[1].Enabled {
		t.Errorf("one added again is disabled, as the one removed was: %+v", rows)
	}
	mustCLI(t, cfg, "providers", "remove", "desk")
	mustCLI(t, cfg, "settings", "reset", "llm.backend")
	mustCLI(t, cfg, "providers", "remove", "claude-code")
	if rows := cliJSON[[]views.ProviderView](t, cfg, "providers", "list"); len(rows) != 0 {
		t.Fatalf("%+v", rows)
	}
}

func TestAuthStatusUnreadable(t *testing.T) {
	locked := lockedSecrets{secrets.NewMemory()}
	swap(t, &secretStore, func(string) secrets.Store { return locked })
	swap(t, &enginetest.Secrets, secrets.Store(locked))
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.AddProvider(t, cfg, "anthropic", map[string]string{"url": api.AnthropicURL})
	enginetest.AddProvider(t, cfg, "claude-code", nil)
	enginetest.Daemon(t, cfg)
	got := map[string]views.SignInView{}
	for _, r := range cliJSON[[]views.SignInView](t, cfg, "auth", "status") {
		got[r.Name] = r
	}
	for _, name := range []string{"anthropic", "claude-code"} {
		if r, ok := got[name]; !ok || !r.SignedIn || r.Actions.Has("sign-in") || !strings.Contains(r.Unreadable, "can't be read: the keychain is locked") {
			t.Errorf("%s: %+v (listed %v)", name, r, ok)
		}
	}
}

type lockedSecrets struct{ *secrets.Memory }

func (lockedSecrets) Get(string) (string, error) { return "", errors.New("the keychain is locked") }

func TestCodexBackend(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.RunOn(t, cfg, "codex", nil)
	a := enginetest.Load(t, cfg)
	t.Setenv("PATH", t.TempDir())
	_ = os.WriteFile(a.Layout.LoginPath(), []byte(t.TempDir()), 0o600)
	enginetest.Daemon(t, cfg)
	if p := setupAbout(t, cfg, "Codex isn't installed"); p == nil || setupAbout(t, cfg, "usage") != nil {
		t.Errorf("setup on codex: %+v", cliJSON[views.SetupOutput](t, cfg, "setup"))
	}
	if is := cliJSON[[]views.ProviderView](t, cfg, "providers", "list")[0]; is.SignIn.State != "Not known" || len(is.SignIn.Actions) != 0 {
		t.Errorf("Codex isn't there to sign in to: %+v", is.SignIn)
	}
	if out, _ := cli(t, cfg, "usage"); !strings.Contains(out, "No usage limit") {
		t.Errorf("usage: %s", out)
	}
	cliFails(t, cfg, "isn't on PATH", "auth", "login", "codex")
}
