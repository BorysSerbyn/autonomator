package api

import (
	"net/url"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type Connection struct {
	URL, Model, App, KeepAlive string
	Context                    int
}

const (
	URLField       = "url"
	ModelField     = "model"
	ContextField   = "context"
	AppField       = "app"
	KeepAliveField = "keep-alive"
)

var Fields = []settings.Field{
	{
		Name: URLField, Type: settings.TypeString, Default: "",
		Description: "The URL of its API. Anthropic's (" + AnthropicURL + ") speaks its own protocol and its runs count toward " +
			"the llm.budget.* budgets at list prices; any other URL speaks the OpenAI-compatible one: OpenAI's " +
			"(https://api.openai.com/v1), DeepSeek, Kimi, or your own server such as Ollama (" + OllamaURL + "), " +
			"llama.cpp's llama-server, vLLM or LM Studio (experimental, untested); those runs have no list price. Its key: " +
			"`auth login <name>` (Ollama needs none), which goes to this server only.",
	},
	{
		Name: ModelField, Type: settings.TypeString, Default: "",
		Description: "The model prompts run on with it: its name on that API (e.g. claude-sonnet-5-5, gpt-5.5, qwen3:8b). " +
			"It replaces the model a prompt names, unless that's one named for the API's protocol (anthropic/<model> on " +
			"Anthropic's API; openai/<model> on any other, so a model whose name has a slash is written openai/org/model, " +
			"e.g. openai/hf.co/org/model). Empty: each prompt's own.",
	},
	{
		Name: ContextField, Type: settings.TypeInt, Default: 0, Min: new(0.0), Unit: "tokens",
		Description: "How much the model holds at once, prompt and answer together. Below 16000, a run isn't asked for its " +
			"outcome, which leaves the room to the prompt: it's done if what the app checks itself held. 0: what autonomator " +
			"knows of the model, as it does of Apple's; if nothing, it's asked.",
	},
	{
		Name: AppField, Type: settings.TypeString, Default: "",
		Description: "The app that serves its URL on this machine (`apps list` names them): it's kept open, and the backend " +
			"is red while it's closed. Empty: none, the server is looked after elsewhere.",
	},
	{
		Name: KeepAliveField, Type: settings.TypeString, Default: "1m",
		Description: "How long an OpenAI-compatible server keeps the model loaded after the last request from anyone, sent " +
			"with each request (Ollama's keep_alive; other servers ignore it). 0 unloads after each request; empty leaves " +
			"the server's own.",
	},
}

func ConnectionIn(vals settings.Values, key func(field string) string) Connection {
	return Connection{URL: vals.String(key(URLField)), Model: vals.String(key(ModelField)), App: vals.String(key(AppField)),
		KeepAlive: vals.String(key(KeepAliveField)), Context: vals.Int(key(ContextField))}
}

const Settings = "providers"

func Setting(connection, field string) string { return Settings + "." + connection + "." + field }

func (c Connection) Key(name string) llm.Key {
	k := llm.Key{Name: name, Kind: "api-key", Key: SecretKey(name, c.URL), Label: "the API key of " + name + " (" + c.URL + ")", Optional: true}
	if Protocol(c.URL) == AnthropicProtocol {
		k.Label, k.Optional = "your Anthropic API key", false
	}
	return k
}

func SecretKey(connection, server string) string {
	return "provider/" + connection + "/" + origin(server)
}

var usualPorts = map[string]string{"http": "80", "https": "443"}

func origin(server string) string {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" {
		return server
	}
	scheme, host := strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	return scheme + "://" + strings.TrimSuffix(host, ":"+usualPorts[scheme])
}
