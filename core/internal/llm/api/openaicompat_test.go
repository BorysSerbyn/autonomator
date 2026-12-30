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
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type toolCall struct {
	name string
	args map[string]any
}

type fakeOpenAI struct {
	t               *testing.T
	turns           [][]toolCall
	fail            int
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
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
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

const compatRoutine = "{{role \"system\"}}You post updates.\n{{role \"user\"}}Post today's update."

func reportCall(outcome string) toolCall {
	return toolCall{llm.OutcomeTool, map[string]any{"outcome": outcome, "reason": "posted the update"}}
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
	_, err := b.Run(context.Background(), llm.Job{Name: "r", Source: "---\nmodel: anthropic/claude-sonnet-5-5\n---\nGo.", Model: model, MaxTurns: 3})
	return err
}

func TestAnthropicProtocol(t *testing.T) {
	anthropicAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	defer anthropicAPI.Close()
	t.Setenv("ANTHROPIC_BASE_URL", anthropicAPI.URL)
	b := &Genkit{Connection: Connection{URL: AnthropicURL}, Connected: "mine", APIKey: "sk-ant-test"}
	if err := runModel(b, "claude-sonnet-5-5"); err == nil || !strings.Contains(err.Error(), "418") {
		t.Errorf("a model of its own: %v", err)
	}
	if err := runModel(b, ""); err == nil || !strings.Contains(err.Error(), "no model is chosen for mine") {
		t.Errorf("no model, but its file's: %v", err)
	}
}

func TestOpenAIProtocol(t *testing.T) {
	f := &fakeOpenAI{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()
	b := &Genkit{Connection: Connection{URL: srv.URL + "/v1", Model: "qwen3:8b"}}
	for model, want := range map[string]string{
		"":                    "qwen3:8b",
		"gpt-5.5":             "gpt-5.5",
		"hf.co/unsloth/gemma": "hf.co/unsloth/gemma",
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
	if err := runModel(&keyed, ""); err != nil || len(f.auth) != 1 || f.auth[0] != "Bearer sk-local" {
		t.Errorf("with a key: %v, %q", err, f.auth)
	}

	none := &Genkit{Connection: Connection{URL: srv.URL + "/v1"}, Connected: "mine"}
	if err := runModel(none, ""); err == nil || !strings.Contains(err.Error(), "no model is chosen for mine") {
		t.Errorf("no model at all: %v", err)
	}
}

func TestAServerSaysWhichModelsItHas(t *testing.T) {
	answering := func(body string) OpenAICompat {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer right" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)
		return OpenAICompat{Connected: "mine", BaseURL: srv.URL, APIKey: "right"}
	}
	at := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
	for body, want := range map[string]llm.ServedModel{
		`{"data":[{"id":"gpt-6.2-sol","created":1791504000}]}`:                                    {ID: "gpt-6.2-sol", Released: at},
		`{"data":[{"id":"claude-haiku-5-5","line":"haiku","created_at":"2026-10-09T00:00:00Z"}]}`: {ID: "claude-haiku-5-5", Family: "haiku", Released: at},
		`{"data":[{"id":"qwen3:8b","created":"unknown","line":null}]}`:                            {ID: "qwen3:8b"},
	} {
		if is := answering(body).Served(t.Context()); is.Problem != "" || !is.Listed || len(is.Models) != 1 || is.Models[0] != want {
			t.Errorf("%s: %+v", body, is)
		}
	}
	noKey := answering("")
	noKey.APIKey = ""
	for want, on := range map[string]OpenAICompat{
		"needs an API key (HTTP 401): `autono auth login mine`": noKey,
		"nothing answers at": {BaseURL: closedURL(t) + "/v1"},
	} {
		if is := on.Served(t.Context()); is.Listed || !strings.Contains(is.Problem, want) {
			t.Errorf("%+v, want %q", is, want)
		}
	}
	if err := (OpenAICompat{BaseURL: "localhost:11434"}).CheckURL(); err == nil {
		t.Error("a URL without a scheme was taken")
	}
}

func TestAModelAServersListLacksIsAskedForByName(t *testing.T) {
	serves := func(list string, has map[string]string) OpenAICompat {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			name, byName := strings.CutPrefix(r.URL.Path, "/v1/models/")
			switch id := has[name]; {
			case !byName:
				_, _ = io.WriteString(w, list)
			case id == "":
				w.WriteHeader(http.StatusNotFound)
			default:
				_, _ = io.WriteString(w, `{"id":"`+id+`"}`)
			}
		}))
		t.Cleanup(srv.Close)
		return OpenAICompat{BaseURL: srv.URL + "/v1"}
	}
	list := `{"data":[{"id":"acme-large-4"},{"id":"acme-small-3","created":3}]}`
	itself := map[string]string{"acme-large-4": "acme-large-4", "acme-tiny-1": "acme-tiny-1-20261001"}
	for _, tc := range []struct {
		on                  OpenAICompat
		named, exact, wrong string
	}{
		{on: serves(list, itself), named: "acme-tiny-1", exact: "acme-tiny-1-20261001"},
		{on: serves(list, itself), named: "small", exact: "acme-small-3"},
		{on: serves(list, itself), named: "acme-tiny-9", wrong: "doesn't have the model acme-tiny-9"},
		{on: serves(list, itself), named: "org/acme", exact: "org/acme"},
		{on: serves(list, nil), named: "acme-tiny-1", exact: "acme-tiny-1"},
		{on: serves(`{"data":[]}`, nil), named: "acme-tiny-1", wrong: "doesn't have the model acme-tiny-1"},
	} {
		id, err := tc.on.Served(t.Context(), tc.named).Exactly(tc.named)
		if id != tc.exact || (err == nil) != (tc.wrong == "") || err != nil && !strings.Contains(err.Error(), tc.wrong) {
			t.Errorf("%s: %q %v, want %q %q", tc.named, id, err, tc.exact, tc.wrong)
		}
	}
}

func TestAServerWithNoListOfItsModelsIsntBroken(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError, 0} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if status == 0 {
				<-r.Context().Done()
				return
			}
			w.WriteHeader(status)
		}))
		t.Cleanup(srv.Close)
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		is := OpenAICompat{BaseURL: srv.URL, APIKey: "k"}.Served(ctx, "small")
		cancel()
		if id, err := is.Exactly("small"); is.Problem != "" || is.NeedsKey || is.Unlisted == "" || id != "small" || err != nil {
			t.Errorf("HTTP %d: %+v", status, is)
		}
	}
}

func runOptions(t *testing.T, f *fakeOpenAI, effort, keepAlive string) error {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return runOptionsOn(srv, effort, keepAlive)
}

func runOptionsOn(srv *httptest.Server, effort, keepAlive string) error {
	ag := testAgent(0, false, nil)
	ag.Backend = &Genkit{Connection: Connection{URL: srv.URL + "/v1", KeepAlive: keepAlive}}
	_, err := ag.Run(context.Background(), llm.Request{Name: "r", Source: compatRoutine, Servers: []string{"chat"}, Tools: []string{"read", "post"}, Model: "qwen3:1.7b", Effort: effort})
	return err
}

func TestLocalEffortAndKeepAlive(t *testing.T) {
	for _, tc := range []struct {
		effort, keepAlive string
		refuse            bool
		wantEffort, want  string
	}{
		{"", "1m0s", false, "", `"1m0s"`},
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
	if err := runOptions(t, f, "max", ""); err == nil || !strings.Contains(err.Error(), "has no effort \"max\": it takes none, low, medium, high") || len(f.requests) != 0 {
		t.Errorf("max: %v, %d requests", err, len(f.requests))
	}
	f = &fakeOpenAI{t: t, badRequest: "context length exceeded"}
	if err := runOptions(t, f, "", "1m0s"); err == nil || !strings.Contains(err.Error(), "context length exceeded") || len(f.requests) != 1 {
		t.Errorf("another bad request: %v, %d requests", err, len(f.requests))
	}
}

func TestARefusedEffortSaysNothingOfKeepAlive(t *testing.T) {
	f := &fakeOpenAI{t: t, badRequest: "unknown parameter: reasoning_effort"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	if err := runOptionsOn(srv, "low", "1m0s"); err == nil || !strings.Contains(err.Error(), "reasoning_effort") {
		t.Fatalf("a refused effort: %v", err)
	}
	f.badRequest, f.requests, f.turns = "", nil, [][]toolCall{{{"read", map[string]any{}}}, {reportCall("done")}}
	if err := runOptionsOn(srv, "", "1m0s"); err != nil {
		t.Fatal(err)
	}
	for i, r := range f.requests {
		if string(r.KeepAlive) != `"1m0s"` {
			t.Errorf("request %d of the next run: keep_alive %s", i, r.KeepAlive)
		}
	}
}

func TestAnAnswerThatIsntWholeFailsASmallModelsRun(t *testing.T) {
	const plain, shaped = "Describe it.", "---\noutput:\n  schema:\n    shows: string\n---\nDescribe it."
	for _, tc := range []struct{ source, finish, content, want string }{
		{plain, "content_filter", "I can't help with that", "refused to answer"},
		{shaped, "content_filter", `{"shows":"a pa`, "refused to answer"},
		{shaped, "length", `{"shows":"a pa`, "ran out of room"},
		{shaped, "stop", `{"shows":"a page"}`, ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
				"message": map[string]any{"role": "assistant", "content": tc.content}, "finish_reason": tc.finish}}})
		}))
		ag := &llm.Agent{Backend: &Genkit{Connection: Connection{URL: srv.URL + "/v1", Context: 4096}}}
		res, err := ag.Run(context.Background(), llm.Request{Name: "r", Source: tc.source, Model: "small"})
		srv.Close()
		if tc.want == "" && (err != nil || !res.NotAsked) || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s, %s: %v, want %q", tc.finish, tc.content, err, tc.want)
		}
	}
}

func TestTheServersAppAndAppleContextGoWithTheURL(t *testing.T) {
	swapped := KnownAPIs
	t.Cleanup(func() { KnownAPIs = swapped })
	KnownAPIs = []KnownAPI{{URL: "http://localhost:11434/v1", Model: "built-in", Context: 4096}}
	for _, tc := range []struct {
		url, model, app string
		context         int
	}{
		{"http://localhost:11434/v1", "built-in", "server", 4096},
		{"http://127.0.0.1:11434/v1", "qwen3:8b", "server", 0},
		{"https://api.openai.com/v1", "built-in", "", 0},
		{AnthropicURL, "", "", 0},
	} {
		to := Connection{URL: tc.url, Model: tc.model, App: "server"}
		env := llm.Env{Secrets: secrets.NewMemory()}
		if err := env.Secrets.Set(SecretKey("mine", tc.url), "sk"); err != nil {
			t.Fatal(err)
		}
		b := New("mine", to, env)
		sized, _ := b.Able().(interface{ ContextSize() int })
		if app := b.App(); app != tc.app || sized.ContextSize() != tc.context {
			t.Errorf("%s with %s: app %q, context %d", tc.url, tc.model, app, sized.ContextSize())
		}
	}
}

func TestAKeyIsKeptForItsConnectionAndItsServer(t *testing.T) {
	is := SecretKey("mine", "https://api.example.com/v1")
	for _, same := range []string{"https://API.example.com:443/v2", "https://api.example.com"} {
		if SecretKey("mine", same) != is {
			t.Errorf("%s is the same server", same)
		}
	}
	for _, other := range []string{"http://api.example.com/v1", "https://api.example.com:8443/v1", "https://api.example.org/v1", "https://example.com/v1", "https://api.example.com@evil.example/v1"} {
		if SecretKey("mine", other) == is {
			t.Errorf("%s gets the key of another server", other)
		}
	}
	if SecretKey("other", "https://api.example.com/v1") == is {
		t.Error("another connection gets its key")
	}
}

func TestAServerIsHeldToTheSchemaOnlyWithoutTools(t *testing.T) {
	const source = "---\noutput:\n  schema:\n    shows: string\n---\nDescribe it."
	for _, tc := range []struct {
		tools  []llm.Tool
		format string
		pasted bool
	}{
		{nil, "json_schema", false},
		{[]llm.Tool{{Name: "read", InputSchema: map[string]any{"type": "object"}}}, "json_object", true},
	} {
		var sent string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			sent = string(b)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"shows\":\"a page\"}"},"finish_reason":"stop"}]}`)
		}))
		out, err := (&Genkit{Connection: Connection{URL: srv.URL + "/v1"}}).Run(context.Background(), llm.Job{Name: "r", Model: "small", Source: source, Tools: tc.tools, MaxTurns: 2})
		srv.Close()
		if err != nil || out.Structured == nil {
			t.Fatalf("%s: %v, %+v", tc.format, err, out)
		}
		if !strings.Contains(sent, `"type":"`+tc.format+`"`) || strings.Contains(sent, "conform to the following schema") != tc.pasted {
			t.Errorf("want %s, the schema in the prompt %v: sent %s", tc.format, tc.pasted, sent)
		}
	}
}
