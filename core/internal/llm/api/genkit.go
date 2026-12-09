package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/core/api"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/anthropic"
	"github.com/firebase/genkit/go/plugins/compat_oai"
	"github.com/firebase/genkit/go/plugins/middleware"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// APIBackend is the llm.backend Genkit runs: a model API at llm.api.url.
const APIBackend = "api"

// The protocols the api backend speaks: Anthropic's on its API, the OpenAI-compatible one anywhere else.
const (
	AnthropicProtocol = "anthropic"
	OpenAIProtocol    = "openai"
)

// AnthropicURL is Anthropic's API, llm.api.url's default.
const AnthropicURL = "https://api.anthropic.com"

// Model providers a routine's model names on the api backend, besides llm's.
const (
	// LocalProvider and FormerLocalProvider are former names of OpenAIProvider on the api backend, still taken.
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

// Model is the model ID a routine naming model runs at serverURL, with llm.api.model def.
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

// Genkit runs the model loop in-process with Genkit, on the model API at URL in its protocol (APIProtocol).
type Genkit struct {
	URL, APIKey, Model, KeepAlive string
}

// Name implements Backend.
func (b *Genkit) Name() string { return APIBackend }

// Server is the model API as an OpenAI-compatible server, for the OpenAI-compatible protocol.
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
	if protocol == OpenAIProtocol {
		// A tool error goes back to the model, as on agent CLI backends,
		// including input that doesn't fit the tool's schema or a tool that
		// doesn't exist (smaller models get these wrong more often): the
		// outcome rules still fail a run whose write didn't happen.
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
		// Only Anthropic's models have a list price: others' cost is unknown, and isn't counted toward the LLM
		// budgets (no warning: there's no price to miss).
		if protocol == AnthropicProtocol {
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
