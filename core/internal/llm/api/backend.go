// Package api is the api backend: Genkit runs the model loop against a model
// API at llm.api.url, Anthropic's or any OpenAI-compatible one, with its key.
package api

import (
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// The api backend's settings.
const (
	URLSetting       = "llm.api.url"
	ModelSetting     = "llm.api.model"
	KeepAliveSetting = "llm.api.keep-alive"
)

// The api backend's keys, one per protocol.
const (
	AnthropicKey   = "anthropic-api-key"
	LocalKey       = "local-api-key"
	FormerLocalKey = "openai-compat-api-key"
)

// KeyOf is the key the api backend reads on protocol.
func KeyOf(protocol string) llm.Key {
	if protocol == AnthropicProtocol {
		return llm.Key{Name: APIBackend, Kind: "api-key", Key: AnthropicKey, Label: "your Anthropic API key"}
	}
	return llm.Key{Name: APIBackend, Kind: "api-key", Key: LocalKey, Former: []string{FormerLocalKey}, Label: "the model API's key", Optional: true}
}

// KeyNamed is the key a former name of the api backend's names: anthropic
// is Anthropic's API's, local and openai-compat the OpenAI-compatible one's.
func KeyNamed(name string) (llm.Key, bool) {
	switch name {
	case "anthropic":
		return KeyOf(AnthropicProtocol), true
	case LocalProvider, FormerLocalProvider:
		return KeyOf(OpenAIProtocol), true
	}
	return llm.Key{}, false
}

// Note says in words what a model API's URL is, when it's a well-known one.
func Note(url string) string {
	switch {
	case url == settings.OllamaURL:
		return " (Ollama on this machine)"
	case Protocol(url) == AnthropicProtocol:
		return " (Anthropic's API)"
	}
	return ""
}

// backend is the api backend: a model API at llm.api.url, with its key.
type backend struct{ env llm.Env }

// New is the api backend on e.
func New(e llm.Env) llm.Backend { return &backend{env: e} }

// Load is the api backend as the settings and the stored key make it.
func Load(e llm.Env) (Genkit, error) {
	vals, err := e.Settings()
	if err != nil {
		return Genkit{}, err
	}
	g := Genkit{URL: vals.String(URLSetting), Model: vals.String(ModelSetting), KeepAlive: vals.String(KeepAliveSetting)}
	if g.KeepAlive != "" {
		d, err := time.ParseDuration(g.KeepAlive)
		if err != nil || d < 0 {
			return Genkit{}, fmt.Errorf("%s %q: want a duration like 1m (0 unloads after each request), or empty: `%s settings set %s 1m`",
				KeepAliveSetting, g.KeepAlive, product.Command, KeepAliveSetting)
		}
		g.KeepAlive = d.String()
	}
	if g.APIKey, err = KeyOf(Protocol(g.URL)).Stored(e.Secrets); err != nil {
		return Genkit{}, fmt.Errorf("can't read the model API's key: %w", err)
	}
	return g, nil
}

// server is the API as set up, and what keeps it from running routines,
// with the sign-in that fixes it.
func (b *backend) server() (g Genkit, p *llm.Problem, signIn string) {
	g, err := Load(b.env)
	switch {
	case err != nil:
		return g, &llm.Problem{Text: err.Error()}, ""
	case Protocol(g.URL) == AnthropicProtocol && g.APIKey == "":
		return g, &llm.Problem{Text: "no API key is stored for Anthropic's API", Fix: product.Command + " auth login " + APIBackend}, APIBackend
	case Protocol(g.URL) == AnthropicProtocol:
		return g, nil, ""
	}
	if err := g.Server().CheckURL(); err != nil {
		return g, &llm.Problem{Text: "llm.api.url can't be used: " + err.Error(), Fix: product.Command + " settings set " + URLSetting + " <url>"}, ""
	}
	return g, nil, ""
}

func (*backend) Name() string { return APIBackend }

func (b *backend) New() (llm.Runner, error) {
	g, p, _ := b.server()
	if p != nil {
		return nil, p.Err()
	}
	return &g, nil
}

func (*backend) Experimental() bool { return false }
func (*backend) Settings() []string { return []string{URLSetting, ModelSetting} }
func (*backend) ModelProviders() []string {
	return []string{llm.AnthropicProvider, llm.OpenAIProvider, LocalProvider}
}
func (*backend) DefaultModel() string {
	return "llm.api.model, which also runs every model not named for llm.api.url's protocol; else the routine's own"
}
func (*backend) Builtins() *llm.BuiltinSet                        { return nil }
func (*backend) CheckBuiltins([]string) error                     { return nil }
func (*backend) PlanUsage(context.Context) ([]usage.Limit, error) { return nil, nil }
func (*backend) MCPProblem(context.Context) (string, bool, error) { return "", false, nil }
func (*backend) ConnectMCP(context.Context, []string) (bool, bool, error) {
	return false, false, nil
}

func (b *backend) AgentModel(model string) (string, error) {
	g, err := Load(b.env)
	if err != nil {
		return "", err
	}
	return Model(g.URL, model, g.Model)
}

func (b *backend) Ready() (string, string) {
	if _, p, signIn := b.server(); p != nil {
		return p.Text, signIn
	}
	return "", ""
}

func (b *backend) ModelProblem(model string) *llm.Problem {
	if model == "" {
		return nil
	}
	g, p, _ := b.server()
	if p != nil {
		return p
	}
	if _, err := Model(g.URL, model, g.Model); err != nil {
		return &llm.Problem{Text: err.Error(), Fix: product.Command + " settings set " + ModelSetting + " <model>"}
	}
	return nil
}

func (b *backend) ReachModel(ctx context.Context, model string) *llm.Problem {
	g, p, _ := b.server()
	if p != nil || Protocol(g.URL) == AnthropicProtocol {
		return nil
	}
	id, err := Model(g.URL, model, g.Model)
	if err != nil {
		return nil
	}
	if err := g.Server().Probe(ctx, id); err != nil {
		return &llm.Problem{Text: "it runs on " + id + ", but " + err.Error()}
	}
	return nil
}

// Usage: runs on Anthropic's API are priced, against the llm.budget.* budgets.
func (b *backend) Usage() string {
	if g, err := Load(b.env); err == nil && Protocol(g.URL) == AnthropicProtocol {
		return usage.KindBudget
	}
	return usage.KindNone
}

// Keys: the key of the protocol llm.api.url speaks (Anthropic's when the
// settings can't be read).
func (b *backend) Keys() []llm.Key {
	protocol := AnthropicProtocol
	if vals, err := b.env.Settings(); err == nil {
		protocol = Protocol(vals.String(URLSetting))
	}
	return []llm.Key{KeyOf(protocol)}
}
