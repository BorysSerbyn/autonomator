package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// writeRoutine writes a routine running model and returns it, loaded.
func writeRoutine(t *testing.T, a *App, name, model string) routines.Routine {
	t.Helper()
	dir := a.Layout.Routines()
	_ = os.MkdirAll(dir, 0o700)
	src := "---\nmodel: " + model + "\n---\nGo.\n"
	if model == "" {
		src = "Go.\n"
	}
	if err := os.WriteFile(filepath.Join(dir, name+".prompt"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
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

func setSetting(t *testing.T, a *App, key, value string) {
	t.Helper()
	if _, err := (settings.Store{Path: a.Layout.Config()}).Set(key, value); err != nil {
		t.Fatal(err)
	}
}

func problemsOf(a *App, r routines.Routine) string {
	var out []string
	for _, p := range a.Assess(a.LLM(r, nil)).Problems {
		out = append(out, p.Text+" [fix: "+p.Fix+"]")
	}
	return strings.Join(out, "; ")
}

// On Anthropic's API (llm.api.url's default) its own key is needed; a routine runs its own anthropic/<model>, and
// llm.api.model replaces any other.
func TestAPIOnAnthropic(t *testing.T) {
	a := testApp(t)
	if b, err := a.BackendReady(); err != nil || b.Problem != "no API key is stored for Anthropic's API" || b.SignIn != "api" {
		t.Errorf("no key: %+v %v", b, err)
	}
	claude := writeRoutine(t, a, "claude", "anthropic/claude-sonnet-5-5")
	if p := problemsOf(a, claude); p != "no API key is stored for Anthropic's API [fix: autono auth login api]" {
		t.Errorf("claude, no key: %s", p)
	}
	_ = a.Connector.Secrets.Set(api.LocalKey, "sk-local")
	if b, _ := a.BackendReady(); b.Problem == "" {
		t.Errorf("an OpenAI-compatible server's key used on Anthropic's API: %+v", b)
	}
	_ = a.Connector.Secrets.Set(api.AnthropicKey, "sk-ant")
	if b, _ := a.BackendReady(); b.Problem != "" || b.Status() != "Runs with api, ready" {
		t.Errorf("the key: %+v", b)
	}
	if g, _ := api.Load(a.LLMEnv()); g.APIKey != "sk-ant" {
		t.Errorf("key %q", g.APIKey)
	}
	if p := problemsOf(a, claude); p != "" {
		t.Errorf("claude: %s", p)
	}
	other := writeRoutine(t, a, "other", "openai/gpt-5.5")
	if p := problemsOf(a, other); !strings.Contains(p, "isn't one https://api.anthropic.com serves") || !strings.Contains(p, "fix: autono settings set llm.api.model <model>") {
		t.Errorf("an OpenAI model on Anthropic's API: %s", p)
	}
	if p := problemsOf(a, writeRoutine(t, a, "none", "")); p != "" {
		t.Errorf("no model: %s", p)
	}
	setSetting(t, a, api.ModelSetting, "claude-haiku-5-5")
	if m, err := api.New(a.LLMEnv()).AgentModel(other.Model); err != nil || m != "claude-haiku-5-5" || problemsOf(a, other) != "" {
		t.Errorf("llm.api.model: %q %v %s", m, err, problemsOf(a, other))
	}
	if m, _ := api.New(a.LLMEnv()).AgentModel(claude.Model); m != "claude-sonnet-5-5" {
		t.Errorf("its own: %q", m)
	}
	setSetting(t, a, "llm.backend", "claude-code")
	if p := problemsOf(a, other); p != "" {
		t.Errorf("on claude-code: %s", p)
	}
}

// Any other URL speaks the OpenAI-compatible protocol: no key needed, llm.api.model replaces a model named for
// Anthropic, its own key is sent, never Anthropic's. Its runs have no cost, and no budget.
func TestAPIOnAnOpenAIServer(t *testing.T) {
	a := testApp(t)
	srv, seen := fakeOllamaSeen(t, "qwen3:8b", "llama3.2:3b")
	_ = a.Connector.Secrets.Set(api.AnthropicKey, "sk-ant")
	for url, want := range map[string]string{"": "no URL is set", "localhost:11434": "isn't an http(s) URL"} {
		setSetting(t, a, api.URLSetting, url)
		if b, _ := a.BackendReady(); !strings.Contains(b.Problem, want) || b.SignIn != "" {
			t.Errorf("%q: %+v", url, b)
		}
	}
	setSetting(t, a, api.URLSetting, srv.URL+"/v1")
	if b, _ := a.BackendReady(); b.Problem != "" {
		t.Errorf("ready: %+v", b)
	}
	claude := writeRoutine(t, a, "claude", "anthropic/claude-sonnet-5-5")
	own := writeRoutine(t, a, "own", "local/llama3.2:3b")
	if p := problemsOf(a, claude); !strings.Contains(p, "settings set llm.api.model") {
		t.Errorf("a Claude routine, no llm.api.model: %s", p)
	}
	setSetting(t, a, api.ModelSetting, "qwen3:8b")
	run := func(r routines.Routine) {
		t.Helper()
		set, err := routines.Load(a.Layout.Routines())
		if err != nil {
			t.Fatal(err)
		}
		res, err := a.Execute(context.Background(), set, r, RunOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Backend != "api" || res.Outcome != "done" || res.CostUSD != 0 {
			t.Errorf("result: %+v", res)
		}
	}
	run(claude)
	run(own)
	got := seen()
	if len(got) != 4 || got[0].model != "qwen3:8b" || got[2].model != "llama3.2:3b" || got[0].auth != "" {
		t.Errorf("requests: %+v", got)
	}
	for _, k := range []string{api.FormerLocalKey, api.LocalKey} {
		_ = a.Connector.Secrets.Set(k, "sk-"+k)
		run(claude)
		if got := seen(); got[len(got)-1].auth != "Bearer sk-"+k {
			t.Errorf("%s wasn't sent: %+v", k, got[len(got)-1])
		}
	}
	u, err := a.Usage(context.Background(), time.Now())
	if err != nil || u.Kind != usage.KindNone || len(u.Windows) != 0 {
		t.Errorf("usage: %+v %v", u, err)
	}
}

// Only runs on Anthropic's API count toward the budgets (claude-api's, its former name, too).
func TestAPIBudgets(t *testing.T) {
	a := testApp(t)
	earlier := time.Now().Add(-time.Hour)
	for i, b := range []string{"api", "claude-api", "claude-code"} {
		if err := history.Save(a.Layout.History(), history.Entry{
			Routine: "r" + b, StartedAt: earlier.Add(time.Duration(i) * time.Second), FinishedAt: &earlier, Outcome: "success",
			Result: &llm.Result{Backend: b, CostUSD: 1},
		}); err != nil {
			t.Fatal(err)
		}
	}
	u, err := a.Usage(context.Background(), time.Now())
	if err != nil || u.Kind != "budget" {
		t.Fatalf("usage: %+v %v", u, err)
	}
	for _, w := range u.Windows {
		if w.SpentUSD == nil || *w.SpentUSD != 2 {
			t.Errorf("%s window spent %v, want 2", w.Name, w.SpentUSD)
		}
	}
	setSetting(t, a, api.URLSetting, "https://api.deepseek.com/v1")
	if u, _ := a.Usage(context.Background(), time.Now()); u.Kind != usage.KindNone {
		t.Errorf("an OpenAI-compatible API has a budget: %+v", u)
	}
}

// fakeOllama serves an OpenAI-compatible API: its models, and a model that
// reports done, then answers.
func fakeOllama(t *testing.T, models ...string) *httptest.Server {
	srv, _ := fakeOllamaSeen(t, models...)
	return srv
}

// seenRequest is a chat completion request the fake server got: the model it
// asked for, and its Authorization header.
type seenRequest struct{ model, auth string }

// fakeOllamaSeen is fakeOllama, and the chat completion requests it got.
func fakeOllamaSeen(t *testing.T, models ...string) (*httptest.Server, func() []seenRequest) {
	t.Helper()
	var mu sync.Mutex
	var seen []seenRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			var data []map[string]string
			for _, m := range models {
				data = append(data, map[string]string{"id": m})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		seen = append(seen, seenRequest{req.Model, r.Header.Get("Authorization")})
		mu.Unlock()
		msg := map[string]any{"role": "assistant", "content": "Done."}
		if req.Messages[len(req.Messages)-1].Role != "tool" {
			msg = map[string]any{"role": "assistant", "content": "", "tool_calls": []map[string]any{{
				"id": "call_1", "type": "function",
				"function": map[string]any{"name": "report_outcome", "arguments": `{"outcome":"done","reason":"did it"}`},
			}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "x", "object": "chat.completion", "model": req.Model,
			"choices": []map[string]any{{"index": 0, "message": msg, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 1000, "completion_tokens": 100, "total_tokens": 1100},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []seenRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]seenRequest(nil), seen...)
	}
}

// Doctor and routines check ask an OpenAI-compatible server whether it answers and has the model; Assess (the
// scheduler's check) never connects, and Anthropic's API isn't asked.
func TestAPIReachModel(t *testing.T) {
	a := testApp(t)
	srv := fakeOllama(t, "qwen3:8b")
	reach := func(r routines.Routine) string {
		rd := a.Assess(a.LLM(r, nil))
		rd.CheckModel(context.Background(), a, r)
		var out []string
		for _, p := range rd.Problems {
			out = append(out, p.Text)
		}
		return strings.Join(out, "; ")
	}
	_ = a.Connector.Secrets.Set(api.AnthropicKey, "sk-ant")
	claude := writeRoutine(t, a, "claude", "anthropic/claude-sonnet-5-5")
	if p := reach(claude); p != "" {
		t.Errorf("Anthropic's API: %s", p)
	}
	setSetting(t, a, api.URLSetting, srv.URL+"/v1")
	setSetting(t, a, api.ModelSetting, "qwen3:8b")
	if p := reach(claude); p != "" {
		t.Errorf("the server has it: %s", p)
	}
	if p := reach(writeRoutine(t, a, "former", "openai-compat/qwen3:8b")); p != "" {
		t.Errorf("the server has it (local's former name): %s", p)
	}
	missing := writeRoutine(t, a, "missing", "openai/qwen3:32b")
	if p := reach(missing); !strings.HasPrefix(p, "it runs on qwen3:32b, but the server at "+srv.URL+"/v1 doesn't have the model qwen3:32b") ||
		!strings.Contains(p, "ollama pull qwen3:32b") {
		t.Errorf("not on the server: %s", p)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	down := "http://" + l.Addr().String() + "/v1"
	_ = l.Close()
	setSetting(t, a, api.URLSetting, down)
	if p := reach(missing); p != "it runs on qwen3:32b, but nothing answers at "+down {
		t.Errorf("down: %s", p)
	}
	if p := problemsOf(a, missing); p != "" {
		t.Errorf("Assess connected: %s", p)
	}
}

// A config written for local reads as api on its server: llm.local.* are llm.api.*, and with no URL of its own,
// Ollama on this machine. One written for claude-api stays on Anthropic's API: its llm.local.* are dropped.
func TestAPIFromLocalConfig(t *testing.T) {
	a := testApp(t)
	for file, want := range map[string]api.Genkit{
		"llm.backend: local\n  llm.local.model: qwen3:8b\n":                                                     {URL: settings.OllamaURL, Model: "qwen3:8b", KeepAlive: "1m0s"},
		"llm.backend: local\n  llm.openai-compat.base-url: http://gpu:8080/v1\n  llm.local.keep-alive: \"0\"\n": {URL: "http://gpu:8080/v1", KeepAlive: "0s"},
		"llm.backend: claude-api\n": {URL: api.AnthropicURL, KeepAlive: "1m0s"},
		"llm.backend: claude-api\n  llm.local.url: http://gpu:8080/v1\n  llm.local.model: qwen3:8b\n": {URL: api.AnthropicURL, KeepAlive: "1m0s"},
	} {
		if err := os.WriteFile(a.Layout.Config(), []byte("settings:\n  "+file), 0o600); err != nil {
			t.Fatal(err)
		}
		b, _ := a.Backend()
		g, err := api.Load(a.LLMEnv())
		if err != nil || b.Name() != "api" || g != want {
			t.Errorf("%q: %s %+v %v", file, b.Name(), g, err)
		}
	}
	setSetting(t, a, api.KeepAliveSetting, "soon")
	if b, _ := a.BackendReady(); !strings.Contains(b.Problem, `llm.api.keep-alive "soon": want a duration like 1m`) {
		t.Errorf("invalid keep-alive: %+v", b)
	}
}

// lockedStore can't be read, like a locked Keychain or keyring.
type lockedStore struct{ *secrets.Memory }

func (lockedStore) Get(string) (string, error) { return "", errors.New("the keychain is locked") }

// A secret that can't be read (a locked Keychain or keyring) is never taken for one that isn't stored: readiness,
// a routine's model, and runs say so.
func TestUnreadableSecrets(t *testing.T) {
	a := testApp(t)
	claude := writeRoutine(t, a, "claude", "anthropic/claude-sonnet-5-5")
	a.Connector.Secrets = lockedStore{secrets.NewMemory()}
	if b, _ := a.BackendReady(); !strings.HasPrefix(b.Problem, "can't read the model API's key: the keychain is locked") || b.SignIn != "" {
		t.Errorf("readiness: %+v", b)
	}
	if p := problemsOf(a, claude); !strings.Contains(p, "can't read the model API's key: the keychain is locked") {
		t.Errorf("claude's model: %s", p)
	}
	if _, err := api.New(a.LLMEnv()).New(); err == nil || !strings.Contains(err.Error(), "can't read the model API's key") {
		t.Errorf("run: %v", err)
	}
}
