package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

type toolCall struct {
	name string
	args map[string]any
}

type fakeOpenAI struct {
	t               *testing.T
	turns           [][]toolCall
	fail            int
	models          []string
	refuseKeepAlive bool
	refused         int
	badRequest      string

	mu       sync.Mutex
	requests []chatRequest
	auth     []string
}

type chatRequest struct {
	Model           string          `json:"model"`
	KeepAlive       json.RawMessage `json:"keep_alive"`
	ReasoningEffort json.RawMessage `json:"reasoning_effort"`
	Messages        []struct {
		Role       string `json:"role"`
		Content    any    `json:"content"`
		ToolCallID string `json:"tool_call_id"`
		ToolCalls  []struct {
			ID       string `json:"id"`
			Function struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
	} `json:"messages"`
	Tools []struct {
		Type     string `json:"type"`
		Function struct {
			Name       string         `json:"name"`
			Parameters map[string]any `json:"parameters"`
		} `json:"function"`
	} `json:"tools"`
}

func (f *fakeOpenAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
		data := []map[string]any{}
		for _, m := range f.models {
			data = append(data, map[string]any{"id": m, "object": "model"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
		return
	case r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions":
		http.NotFound(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		f.t.Errorf("request: %v: %s", err, body)
	}
	if f.refuseKeepAlive && req.KeepAlive != nil {
		f.refused++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"Unrecognized request argument supplied: keep_alive","type":"invalid_request_error"}}`)
		return
	}
	f.requests = append(f.requests, req)
	if f.badRequest != "" {
		w.Header().Set("X-Should-Retry", "false")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"`+f.badRequest+`","type":"invalid_request_error"}}`)
		return
	}
	if f.fail != 0 {
		w.Header().Set("X-Should-Retry", "false")
		w.WriteHeader(f.fail)
		_, _ = io.WriteString(w, `{"error":{"message":"model runner has crashed","type":"server_error"}}`)
		return
	}
	turn := len(f.requests) - 1
	msg := map[string]any{"role": "assistant", "content": "All posted."}
	finish := "stop"
	if turn < len(f.turns) {
		var calls []map[string]any
		for i, c := range f.turns[turn] {
			args, _ := json.Marshal(c.args)
			calls = append(calls, map[string]any{
				"id": "call_" + string(rune('a'+turn)) + string(rune('0'+i)), "type": "function",
				"function": map[string]any{"name": c.name, "arguments": string(args)},
			})
		}
		msg = map[string]any{"role": "assistant", "content": "", "tool_calls": calls}
		finish = "tool_calls"
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "chatcmpl-1", "object": "chat.completion", "created": 1, "model": req.Model,
		"choices": []map[string]any{{"index": 0, "message": msg, "finish_reason": finish}},
		"usage":   map[string]any{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120},
	})
}

const compatRoutine = "---\nmodel: local/qwen3:1.7b\n---\n{{role \"system\"}}You post updates.\n{{role \"user\"}}Post today's update."

func runCompat(t *testing.T, f *fakeOpenAI, key string, dryRun bool) (*llm.Result, error) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	ag := testAgent(0, dryRun, nil)
	ag.Backend = &Genkit{URL: srv.URL + "/v1", APIKey: key}
	return ag.Run(context.Background(), llm.Request{Name: "r", Source: compatRoutine, Servers: []string{"chat"}, Tools: []string{"read", "post"}})
}

func reportCall(outcome string) toolCall {
	return toolCall{llm.OutcomeTool, map[string]any{"outcome": outcome, "reason": "posted the update"}}
}

func TestOpenAICompatRunCallsToolsThroughTheGateway(t *testing.T) {
	f := &fakeOpenAI{t: t, turns: [][]toolCall{
		{{"read", map[string]any{}}, {"delete_everything", map[string]any{}}},
		{{"post", map[string]any{}}, reportCall(llm.OutcomeDone)},
	}}
	res, err := runCompat(t, f, "sk-test", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "All posted." || res.Outcome != llm.OutcomeDone || res.Backend != "api" || len(res.Writes) != 1 || res.Calls[0].Tool != "read" {
		t.Errorf("result: %+v", res)
	}
	if res.InputTokens != 300 || res.OutputTokens != 60 || res.CostUSD != 0 {
		t.Errorf("usage: %d in, %d out, $%v", res.InputTokens, res.OutputTokens, res.CostUSD)
	}
	if len(f.requests) != 3 {
		t.Fatalf("%d model calls, want 3", len(f.requests))
	}
	for _, h := range f.auth {
		if h != "Bearer sk-test" {
			t.Errorf("Authorization = %q", h)
		}
	}
	first := f.requests[0]
	var tools []string
	for _, tool := range first.Tools {
		tools = append(tools, tool.Function.Name)
	}
	if first.Model != "qwen3:1.7b" || strings.Join(tools, ",") != "post,read,report_outcome" {
		t.Errorf("model %q, tools offered: %v", first.Model, tools)
	}
	if sys := first.Messages[0]; sys.Role != "system" || !strings.Contains(sys.Content.(string), llm.OutcomeTool) {
		t.Errorf("system message: %+v", sys)
	}
	var call, result, errs bool
	for _, m := range f.requests[1].Messages {
		call = call || m.Role == "assistant" && len(m.ToolCalls) == 2 && m.ToolCalls[0].ID == "call_a0" && m.ToolCalls[0].Function.Name == "read"
		s, _ := m.Content.(string)
		result = result || m.Role == "tool" && m.ToolCallID == "call_a0" && strings.Contains(s, "hello")
		errs = errs || m.Role == "tool" && m.ToolCallID == "call_a1" && strings.Contains(s, "error")
	}
	if !call || !result || !errs {
		t.Errorf("the tool calls and their results weren't sent back: %+v", f.requests[1].Messages)
	}

	t.Setenv("OPENAI_API_KEY", "sk-from-the-environment")
	f = &fakeOpenAI{t: t, turns: [][]toolCall{{{"post", map[string]any{}}, reportCall(llm.OutcomeDone)}}}
	if res, err = runCompat(t, f, "", true); err != nil || !res.DryRun || len(res.Writes) != 1 {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if s, _ := f.requests[1].Messages[len(f.requests[1].Messages)-2].Content.(string); !strings.Contains(s, "DRY RUN") {
		t.Errorf("the model wasn't told the write was intercepted: %+v", f.requests[1].Messages)
	}
	for _, h := range f.auth {
		if h != "" {
			t.Errorf("Authorization without a key = %q", h)
		}
	}

	f = &fakeOpenAI{t: t, fail: http.StatusInternalServerError}
	if _, err = runCompat(t, f, "", false); err == nil || !strings.Contains(err.Error(), "answered with an error (HTTP 500): model runner has crashed") ||
		!strings.Contains(err.Error(), "server at http://127.0.0.1:") {
		t.Errorf("err = %v", err)
	}
}

func closedURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String()
	_ = l.Close()
	return url
}

func runModel(b *Genkit, model string) error {
	src := "---\nmodel: " + model + "\n---\nGo."
	if model == "" {
		src = "Go."
	}
	_, err := b.Run(context.Background(), llm.Job{Name: "r", Source: src, MaxTurns: 3})
	return err
}

func TestAnthropicProtocol(t *testing.T) {
	anthropicAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	defer anthropicAPI.Close()
	t.Setenv("ANTHROPIC_BASE_URL", anthropicAPI.URL)
	b := &Genkit{URL: AnthropicURL, APIKey: "sk-ant-test"}
	for _, model := range []string{"anthropic/claude-sonnet-5-5", "claude-sonnet-5-5"} {
		if err := runModel(b, model); err == nil || !strings.Contains(err.Error(), "418") {
			t.Errorf("%s: %v", model, err)
		}
	}
	if err := runModel(b, "openai/gpt-5.5"); err == nil || !strings.Contains(err.Error(), "settings set llm.api.model") {
		t.Errorf("an OpenAI model on Anthropic's API: %v", err)
	}
	b.Model = "claude-haiku-5-5"
	if err := runModel(b, "openai/gpt-5.5"); err == nil || !strings.Contains(err.Error(), "418") {
		t.Errorf("llm.api.model replaces it: %v", err)
	}
}

func TestOpenAIProtocol(t *testing.T) {
	f := &fakeOpenAI{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()
	b := &Genkit{URL: srv.URL + "/v1", Model: "qwen3:8b"}
	for model, want := range map[string]string{
		"anthropic/claude-sonnet-5-5": "qwen3:8b",
		"openai/gpt-5.5":              "gpt-5.5",
		"local/llama3.2:3b":           "llama3.2:3b",
	} {
		f.requests = nil
		if err := runModel(b, model); err != nil || len(f.requests) != 1 || f.requests[0].Model != want {
			t.Errorf("%q: %v, %+v, want %s", model, err, f.requests, want)
		}
	}
	for _, h := range f.auth {
		if h != "" {
			t.Errorf("Authorization without a key = %q", h)
		}
	}
	f.auth = nil
	keyed := *b
	keyed.APIKey = "sk-local"
	if err := runModel(&keyed, "anthropic/claude-haiku-5-5"); err != nil || len(f.auth) != 1 || f.auth[0] != "Bearer sk-local" {
		t.Errorf("with a key: %v, %q", err, f.auth)
	}

	none := &Genkit{URL: srv.URL + "/v1"}
	for model, want := range map[string]string{"anthropic/claude-sonnet-5-5": "settings set llm.api.model <model>", "": "names no model"} {
		if err := runModel(none, model); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q with no llm.api.model: %v", model, err)
		}
	}
}

func TestOpenAICompatProbe(t *testing.T) {
	f := &fakeOpenAI{t: t, models: []string{"qwen3:latest", "llama3.2:3b"}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := OpenAICompat{BaseURL: srv.URL + "/v1"}
	for model, want := range map[string]string{
		"qwen3":     "",
		"qwen3:32b": "doesn't have the model qwen3:32b (it has qwen3:latest, llama3.2:3b; on Ollama, `ollama pull qwen3:32b`)",
	} {
		err := c.Probe(context.Background(), model)
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", model, err, want)
		}
	}
	if err := (OpenAICompat{BaseURL: srv.URL}).Probe(context.Background(), "qwen3"); err == nil || !strings.Contains(err.Error(), "usually ends in /v1") {
		t.Errorf("without /v1: %v", err)
	}
	if err := (OpenAICompat{BaseURL: closedURL(t) + "/v1"}).Probe(context.Background(), "qwen3"); err == nil || !strings.Contains(err.Error(), "nothing answers at") {
		t.Errorf("unreachable: %v", err)
	}

	keyed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer right" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-chat"}]}`)
	}))
	defer keyed.Close()
	for key, want := range map[string]string{
		"":      "needs an API key (HTTP 401): `autono auth login api`",
		"right": "",
	} {
		err := (OpenAICompat{BaseURL: keyed.URL, APIKey: key}).Probe(context.Background(), "deepseek-chat")
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("key %q: %v, want %q", key, err, want)
		}
	}
	if err := (OpenAICompat{BaseURL: "localhost:11434"}).CheckURL(); err == nil {
		t.Error("a URL without a scheme was taken")
	}
}

func runOptions(t *testing.T, f *fakeOpenAI, effort, keepAlive string) error {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	ag := testAgent(0, false, nil)
	ag.Backend = &Genkit{URL: srv.URL + "/v1", KeepAlive: keepAlive}
	_, err := ag.Run(context.Background(), llm.Request{Name: "r", Source: compatRoutine, Servers: []string{"chat"}, Tools: []string{"read", "post"}, Effort: effort})
	return err
}

func TestLocalEffortAndKeepAlive(t *testing.T) {
	for _, tc := range []struct {
		effort, keepAlive string
		refuse            bool
		wantEffort, want  string
	}{
		{"default", "1m0s", false, "", `"1m0s"`},
		{"high", "", false, `"high"`, ""},
		{"low", "1m0s", true, `"low"`, ""},
	} {
		f := &fakeOpenAI{t: t, refuseKeepAlive: tc.refuse, turns: [][]toolCall{{{"read", map[string]any{}}}, {reportCall("done")}}}
		if err := runOptions(t, f, tc.effort, tc.keepAlive); err != nil {
			t.Fatal(err)
		}
		if len(f.requests) < 3 || tc.refuse != (f.refused == 1) {
			t.Fatalf("%+v: refused %d, %d requests", tc, f.refused, len(f.requests))
		}
		for i, r := range f.requests {
			if string(r.ReasoningEffort) != tc.wantEffort || string(r.KeepAlive) != tc.want {
				t.Errorf("%+v: request %d: reasoning_effort %s, keep_alive %s", tc, i, r.ReasoningEffort, r.KeepAlive)
			}
		}
	}
	f := &fakeOpenAI{t: t, turns: [][]toolCall{{reportCall("done")}}}
	if err := runOptions(t, f, "max", ""); err == nil || !strings.Contains(err.Error(), "isn't one OpenAI-compatible models take") || len(f.requests) != 0 {
		t.Errorf("max: %v, %d requests", err, len(f.requests))
	}
	f = &fakeOpenAI{t: t, badRequest: "context length exceeded"}
	if err := runOptions(t, f, "", "1m0s"); err == nil || !strings.Contains(err.Error(), "context length exceeded") || len(f.requests) != 1 {
		t.Errorf("another bad request: %v, %d requests", err, len(f.requests))
	}
}
