package engine

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// codexOnPath puts a stand-in codex alone on PATH (it's never run: its
// version is answered and the sign-in check is replaced), and makes the
// sign-in check report problem.
func codexOnPath(t *testing.T, problem string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a stand-in codex needs a POSIX file")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	orig := codex.CodexLoginStatus
	codex.CodexLoginStatus = func(context.Context, string, codex.Protocol) (string, error) { return problem, nil }
	codex.ForgetLogin()
	t.Cleanup(func() { codex.CodexLoginStatus = orig; codex.ForgetLogin() })
}

// newBackend is what runs routines on the backend the settings choose.
func newBackend(a *App) (llm.Runner, error) {
	b, err := a.Backend()
	if err != nil {
		return nil, err
	}
	return b.New()
}

func useCodex(t *testing.T, a *App) {
	t.Helper()
	if _, err := (settings.Store{Path: a.Layout.Config()}).Set("llm.backend", "codex"); err != nil {
		t.Fatal(err)
	}
}

func TestCodexReady(t *testing.T) {
	a := testApp(t)
	useCodex(t, a)
	_ = os.WriteFile(a.Layout.LoginPath(), []byte(t.TempDir()), 0o600) // a saved login PATH: not looked up again

	t.Setenv("PATH", t.TempDir())
	if b, err := a.BackendReady(); err != nil || !strings.Contains(b.Problem, "Codex isn't installed") || b.SignIn != "" {
		t.Errorf("not installed: %+v %v", b, err)
	}

	codexOnPath(t, "Not logged in")
	if b, _ := a.BackendReady(); !strings.Contains(b.Problem, "isn't signed in (Not logged in)") || !strings.Contains(b.Problem, "codex login") {
		t.Errorf("not signed in: %+v", b)
	}
	codexOnPath(t, "")
	if b, _ := a.BackendReady(); b.Problem != "" || b.Status() != "Runs with codex (experimental, untested), ready" {
		t.Errorf("ready: %+v", b)
	}
	if _, err := newBackend(a); err != nil {
		t.Errorf("new backend: %v", err)
	}
}

// withCodexVersion makes the stand-in codex report v ("" fails) for one test.
func withCodexVersion(t *testing.T, v string) {
	t.Helper()
	saved := testCodexVersion
	testCodexVersion = v
	undo := llm.SetVersionForTests(testVersion)
	t.Cleanup(func() { undo(); testCodexVersion = saved })
}

// The installed Codex's version picks its implementation; one too old or
// one whose --version fails is the backend's problem, before its sign-in is
// asked, and a run doesn't start on it.
func TestCodexReadinessByVersion(t *testing.T) {
	for _, c := range []struct {
		name, version, problem string
	}{
		{"supported", codex.NewestCodex().Since().String(), ""},
		{"newer", "codex-cli 999.0.0", ""},
		{"too old", "codex-cli 0.0.1", "Codex 0.0.1 is too old: this app needs " + codex.OldestCodex().Since().String() + " or later (update it with `npm install -g @openai/codex@latest`"},
		{"version fails", "", "Codex can't be used: codex --version: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := testApp(t)
			useCodex(t, a)
			codexOnPath(t, "")
			asked := false
			codex.CodexLoginStatus = func(context.Context, string, codex.Protocol) (string, error) { asked = true; return "", nil }
			withCodexVersion(t, c.version)
			st, err := a.BackendReady()
			if err != nil {
				t.Fatal(err)
			}
			if c.problem == "" && st.Problem != "" || !strings.Contains(st.Problem, c.problem) {
				t.Fatalf("problem %q, want %q", st.Problem, c.problem)
			}
			if asked != (c.problem == "") {
				t.Errorf("sign-in asked: %v", asked)
			}
			if _, err := newBackend(a); (err == nil) != (c.problem == "") {
				t.Errorf("new backend: %v", err)
			}
		})
	}
}

// Codex has no usage limit in the app: neither the Claude plan's nor the API
// budgets apply.
func TestCodexUsage(t *testing.T) {
	a := testApp(t)
	useCodex(t, a)
	r, err := a.Usage(context.Background(), time.Now())
	if err != nil || r.Kind != usage.KindNone || r.Over || r.Windows == nil {
		t.Fatalf("usage: %+v %v", r, err)
	}
	for _, key := range []string{"llm.usage-limit", "llm.budget.window-usd"} {
		if s, _ := settings.Lookup(key); s.Backend == "" || s.Backend == "codex" {
			t.Errorf("%s applies on codex", key)
		}
	}
}

// Each backend checks builtinTools in its own names: a routine's Claude Code
// tools are a problem on codex, and Codex's fine.
func TestBuiltinToolsPerBackend(t *testing.T) {
	a := testApp(t)
	dir := a.Layout.Routines()
	_ = os.MkdirAll(dir, 0o700)
	write := func(name, tools string) routines.Routine {
		src := "---\nautonomator.builtinTools: [" + tools + "]\n---\nGo.\n"
		_ = os.WriteFile(filepath.Join(dir, name+".prompt"), []byte(src), 0o600)
		set, err := routines.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		r, err := set.Find(name)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	claude, codex := write("claudeish", "Read, Bash"), write("codexish", "shell, web_search")
	problems := func(r routines.Routine) string {
		var out []string
		for _, p := range a.Assess(a.LLM(r, nil)).Problems {
			out = append(out, p.Text)
		}
		return strings.Join(out, "; ")
	}
	if _, err := (settings.Store{Path: a.Layout.Config()}).Set("llm.backend", "claude-code"); err != nil {
		t.Fatal(err)
	}
	if p := problems(claude); p != "" {
		t.Errorf("claude-code, its tools: %s", p)
	}
	if p := problems(codex); !strings.Contains(p, "isn't a Claude Code tool name") {
		t.Errorf("claude-code, Codex's tools: %q", p)
	}
	useCodex(t, a)
	if p := problems(codex); p != "" {
		t.Errorf("codex, its tools: %s", p)
	}
	if p := problems(claude); !strings.Contains(p, "on the codex backend") || !strings.Contains(p, "isn't a Codex built-in tool") {
		t.Errorf("codex, Claude Code's tools: %q", p)
	}
}

// What each backend says it takes (the guide lists it) is what it takes:
// its model providers, and its built-in tool names.
func TestBackendVocabulary(t *testing.T) {
	a := testApp(t)
	setSetting(t, a, api.ModelSetting, "some-model")
	for _, b := range registry.All(a.LLMEnv()) {
		name := b.Name()
		if name == routines.NoBackend {
			continue
		}
		if len(b.ModelProviders()) == 0 || b.DefaultModel() == "" {
			t.Errorf("%s: no model providers or default model", name)
		}
		for _, p := range b.ModelProviders() {
			if _, err := b.AgentModel(p + "/some-model"); err != nil {
				t.Errorf("%s refuses %s/<model>: %v", name, p, err)
			}
		}
		if _, err := b.AgentModel("nobody/some-model"); err == nil && name != "api" {
			t.Errorf("%s takes a provider it doesn't list", name)
		}
		if b.Builtins() != nil {
			if err := b.CheckBuiltins(b.Builtins().Names()); err != nil {
				t.Errorf("%s refuses its own built-in tools: %v", name, err)
			}
		}
	}
}
