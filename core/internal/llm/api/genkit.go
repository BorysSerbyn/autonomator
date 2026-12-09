// Package api is the api backend: Genkit runs the model loop against a model
// API at llm.api.url, Anthropic's or any OpenAI-compatible one, with its key.
package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/core/api"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/anthropic"
	"github.com/firebase/genkit/go/plugins/compat_oai"
	"github.com/firebase/genkit/go/plugins/middleware"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// The api backend's llm.backend value; the protocols it speaks (Anthropic's
// on its API, AnthropicURL, llm.api.url's default; the OpenAI-compatible one
// elsewhere); former names of OpenAIProvider it still takes.
const (
	APIBackend          = "api"
	AnthropicProtocol   = "anthropic"
	OpenAIProtocol      = "openai"
	AnthropicURL        = "https://api.anthropic.com"
	LocalProvider       = "local"
	FormerLocalProvider = "openai-compat"
)

// Protocol is the protocol the api backend speaks to a URL.
func Protocol(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Hostname() == "api.anthropic.com" {
		return AnthropicProtocol
	}
	return OpenAIProtocol
}

// Providers are the providers whose models a protocol serves.
func Providers(protocol string) []string {
	if protocol == AnthropicProtocol {
		return []string{llm.AnthropicProvider}
	}
	return []string{llm.OpenAIProvider, LocalProvider, FormerLocalProvider}
}

// Model is the model ID a routine's model runs as at serverURL (def: llm.api.model).
func Model(serverURL, model, def string) (string, error) {
	provider, id, prefixed := strings.Cut(model, "/")
	switch {
	case prefixed && id != "" && slices.Contains(Providers(Protocol(serverURL)), provider):
		return id, nil
	case def != "":
		return def, nil
	case model != "" && !prefixed:
		return model, nil
	case model == "":
		return "", fmt.Errorf("the routine names no model, and llm.api.model isn't set: `%s settings set llm.api.model <model>`", product.Command)
	}
	return "", fmt.Errorf("its model %s isn't one %s serves, and llm.api.model isn't set: `%s settings set llm.api.model <model>` "+
		"(the model it runs there)", model, serverURL, product.Command)
}

// OpenAIEfforts are the efforts the OpenAI-compatible protocol takes, sent as reasoning_effort (Ollama's values).
var OpenAIEfforts = []string{"none", "low", "medium", "high"}

// Genkit runs the model loop in-process, on the model API at URL.
type Genkit struct {
	URL, APIKey, Model, KeepAlive string
}

// Name implements Backend.
func (b *Genkit) Name() string { return APIBackend }

// Server is the model API as an OpenAI-compatible server.
func (b *Genkit) Server() OpenAICompat {
	return OpenAICompat{BaseURL: b.URL, APIKey: b.APIKey, KeepAlive: b.KeepAlive}
}

// Run implements Backend.
func (b *Genkit) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	if j.Folder != "" || j.SaveSession || j.SessionID != "" || len(j.BuiltinTools) > 0 {
		return nil, errors.New("folder, session and builtinTools need an agent CLI backend (llm.backend claude-code or codex)")
	}
	protocol := Protocol(b.URL)
	plugins := []api.Plugin{&middleware.Middleware{}}
	provider := llm.OpenAIProvider
	switch {
	case protocol == AnthropicProtocol && j.Effort != "":
		return nil, fmt.Errorf("effort %q isn't supported on Anthropic's API yet; leave it at default, or use an agent CLI backend (claude-code or codex)", j.Effort)
	case protocol == AnthropicProtocol:
		plugins = append(plugins, &anthropic.Anthropic{APIKey: b.APIKey})
		provider = llm.AnthropicProvider
	case j.Effort != "" && !slices.Contains(OpenAIEfforts, j.Effort):
		return nil, fmt.Errorf("effort %q isn't one OpenAI-compatible models take (%s): Ollama knows no other reasoning_effort", j.Effort, strings.Join(OpenAIEfforts, ", "))
	default:
		server := b.Server()
		server.ReasoningEffort = j.Effort
		plugins = append(plugins, &compat_oai.OpenAICompatible{
			Provider: llm.OpenAIProvider, BaseURL: server.BaseURL, APIKey: server.APIKey, Opts: server.requestOptions(),
		})
	}
	g := llm.NewGenkit(ctx, j, genkit.WithPlugins(plugins...))
	for _, t := range j.Tools {
		call := t.Call
		genkit.DefineTool(g, t.Name, t.Description,
			func(tc *ai.ToolContext, input any) (string, error) {
				args, err := llm.ToMap(input)
				if err != nil {
					return "", err
				}
				out, err := call(tc, args)
				if err != nil {
					return "", err
				}
				if out.IsError {
					return "Tool error: " + pluginapi.ResultText(out), nil
				}
				return pluginapi.ResultText(out), nil
			},
			ai.WithInputSchema(t.InputSchema),
		)
	}
	p, err := genkit.LoadPromptFromSource(g, j.Source, j.Name, "")
	if err != nil {
		return nil, fmt.Errorf("prompt %s: %w", j.Name, err)
	}
	req, err := p.Render(ctx, j.Input)
	if err != nil {
		return nil, fmt.Errorf("prompt %s: render: %w", j.Name, err)
	}
	id, err := Model(b.URL, req.Model, b.Model)
	if err != nil {
		return nil, err
	}
	req.Model = provider + "/" + id
	if j.Instructions != "" {
		req.Messages = withSystemText(req.Messages, j.Instructions)
	}
	req.MaxTurns = j.MaxTurns
	req.Tools = nil
	for _, t := range j.Tools {
		req.Tools = append(req.Tools, t.Name)
	}
	if protocol == OpenAIProtocol { // tool errors, bad input included, go back to the model
		req.Use = append(req.Use, &ai.MiddlewareRef{Name: middleware.SoftToolErrors{}.Name()})
	}
	resp, err := genkit.GenerateWithRequest(ctx, g, req, nil, nil)
	if err != nil {
		if protocol == OpenAIProtocol {
			return nil, b.Server().plainError(err)
		}
		return nil, err
	}
	out := &llm.Output{Text: resp.Text()}
	if schema := llm.OutputSchema(req); schema != nil {
		out.Schema = schema
		var v any
		if err := resp.Output(&v); err == nil {
			out.Structured = v
		}
	}
	u := resp.TotalUsage
	if u == nil {
		u = resp.Usage
	}
	if u != nil {
		out.InputTokens, out.OutputTokens, out.CachedTokens = u.InputTokens, u.OutputTokens, u.CachedContentTokens
		if protocol == AnthropicProtocol { // only Anthropic's models have a list price
			out.Model = req.Model
			out.CostUSD, out.Priced = apiCost(req.Model, u.InputTokens, u.OutputTokens, u.CachedContentTokens, u.CacheWriteTokens)
		}
	}
	return out, nil
}

// withSystemText adds text to the prompt's system message, creating one if needed.
func withSystemText(msgs []*ai.Message, text string) []*ai.Message {
	for _, m := range msgs {
		if m.Role == ai.RoleSystem {
			m.Content = append(m.Content, ai.NewTextPart("\n\n"+text))
			return msgs
		}
	}
	return append([]*ai.Message{ai.NewSystemTextMessage(text)}, msgs...)
}

// The api backend's settings, and its keys, one per protocol.
const (
	URLSetting       = "llm.api.url"
	ModelSetting     = "llm.api.model"
	KeepAliveSetting = "llm.api.keep-alive"
	AnthropicKey     = "anthropic-api-key"
	LocalKey         = "local-api-key"
	FormerLocalKey   = "openai-compat-api-key"
)

// SetupHints are setup's question about the api backend (its URL now), its
// settings' commands, and the note on its sign-in command.
func SetupHints(command, now string) (ask string, commands []string, keyNote string) {
	ask = fmt.Sprintf("\nOn api: is the model API %s%s, or which (another URL speaks the OpenAI-compatible protocol: "+
		"OpenAI's, or a server such as Ollama)? And on a server other than Anthropic's, which model should routines run on?", now, Note(now))
	return ask, []string{
		fmt.Sprintf("%s settings set %s <url>   # api only: when the model API isn't %s%s; any other URL speaks the OpenAI-compatible protocol",
			command, URLSetting, now, Note(now)),
		fmt.Sprintf("%s settings set %s <model>   # api only: the model routines run on, its name there (e.g. qwen3:8b)", command, ModelSetting),
	}, "   # api only: its key (Anthropic's and hosted APIs need one; Ollama doesn't)"
}

// KeyOf is the key the api backend reads on protocol.
func KeyOf(protocol string) llm.Key {
	if protocol == AnthropicProtocol {
		return llm.Key{Name: APIBackend, Kind: "api-key", Key: AnthropicKey, Label: "your Anthropic API key", Aliases: []string{"anthropic"}}
	}
	return llm.Key{Name: APIBackend, Kind: "api-key", Key: LocalKey, Former: []string{FormerLocalKey}, Label: "the model API's key", Optional: true,
		Aliases: []string{LocalProvider, FormerLocalProvider}}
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

type backend struct {
	llm.Unsupported
	env llm.Env
}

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

// server is the API as set up, what keeps it from running, and the fix.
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

func (*backend) Info() llm.Info {
	return llm.Info{Settings: []string{URLSetting, ModelSetting}, ModelProviders: []string{llm.AnthropicProvider, llm.OpenAIProvider, LocalProvider},
		DefaultModel: "llm.api.model, which also runs every model not named for llm.api.url's protocol; else the routine's own"}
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

// Keys: llm.api.url's protocol's key (Anthropic's when unreadable), then
// the other's, unlisted.
func (b *backend) Keys() []llm.Key {
	protocol, other := AnthropicProtocol, OpenAIProtocol
	if vals, err := b.env.Settings(); err == nil && Protocol(vals.String(URLSetting)) != AnthropicProtocol {
		protocol, other = other, protocol
	}
	unlisted := KeyOf(other)
	unlisted.Unlisted = true
	return []llm.Key{KeyOf(protocol), unlisted}
}

// price is a model's API list price, in USD per million tokens; cacheRead 0
// prices cache reads as input (the safe side for budgets).
type price struct{ in, out, cacheRead float64 }

// cacheWriteFactor is what a 5-minute prompt-cache write costs relative to input.
const cacheWriteFactor = 1.25

// prices are Anthropic's list prices: a model missing here has no cost, so
// its runs don't count toward the LLM budgets (the run's log says so).
var prices = map[string]price{
	"claude-fable-5-2":  {in: 8, out: 40, cacheRead: 0.20},
	"claude-fable-5-1":  {in: 10, out: 50, cacheRead: 0.25},
	"claude-opus-5-5":   {in: 4, out: 20, cacheRead: 0.20},
	"claude-sonnet-5-5": {in: 2, out: 10, cacheRead: 0.10},
	// Haiku 5.5's dearer tier over 100K tokens isn't told from run totals.
	"claude-haiku-5-5": {in: 0.10, out: 0.50},
}

// apiCost is a run's cost at list prices (input counts cacheRead and
// cacheWrite too); ok is false when the model's price isn't known.
func apiCost(model string, input, output, cacheRead, cacheWrite int) (cost float64, ok bool) {
	p, ok := prices[strings.TrimPrefix(model, "anthropic/")]
	if !ok {
		return 0, false
	}
	readPrice := p.cacheRead
	if readPrice == 0 {
		readPrice = p.in
	}
	uncached := max(input-cacheRead-cacheWrite, 0)
	perToken := func(n int, usdPerM float64) float64 { return float64(n) * usdPerM / 1e6 }
	return perToken(uncached, p.in) + perToken(cacheRead, readPrice) +
		perToken(cacheWrite, p.in*cacheWriteFactor) + perToken(output, p.out), true
}
