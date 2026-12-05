package agent

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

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

// Model providers a routine's model names (<provider>/<model>).
const (
	AnthropicProvider = "anthropic"
	// LocalProvider and FormerLocalProvider are former names of OpenAIProvider on the api backend, still taken.
	LocalProvider       = "local"
	FormerLocalProvider = "openai-compat"
)

// APIProtocol is the protocol the api backend speaks to a URL.
func APIProtocol(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Hostname() == "api.anthropic.com" {
		return AnthropicProtocol
	}
	return OpenAIProtocol
}

// APIProviders are the providers whose models a protocol serves.
func APIProviders(protocol string) []string {
	if protocol == AnthropicProtocol {
		return []string{AnthropicProvider}
	}
	return []string{OpenAIProvider, LocalProvider, FormerLocalProvider}
}

// APIModel is the model ID a routine naming model runs on the api backend at serverURL, with llm.api.model def:
// one named with a provider the URL serves runs as named; any other is replaced by def, or, with no def, runs as
// named when it names no provider.
func APIModel(serverURL, model, def string) (string, error) {
	provider, id, prefixed := strings.Cut(model, "/")
	switch {
	case prefixed && id != "" && slices.Contains(APIProviders(APIProtocol(serverURL)), provider):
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

// LocalEfforts are the routine efforts a model on the OpenAI-compatible protocol takes, sent as
// reasoning_effort: the values Ollama recognises (none turns thinking off). Any other (xhigh, max) fails the
// run before it starts, rather than being sent to a server that may refuse it, or quietly ignore it.
var LocalEfforts = []string{"none", "low", "medium", "high"}

// Genkit runs the model loop in-process with Genkit, on the model API at URL in its protocol (APIProtocol).
// The frontmatter's config applies.
type Genkit struct {
	URL, APIKey string
	// Model is llm.api.model (see APIModel).
	Model string
	// KeepAlive is sent as keep_alive on the OpenAI-compatible protocol (see OpenAICompat).
	KeepAlive string
}

// Name implements Backend.
func (b *Genkit) Name() string { return APIBackend }

// Server is the model API as an OpenAI-compatible server, for the OpenAI-compatible protocol.
func (b *Genkit) Server() OpenAICompat {
	return OpenAICompat{BaseURL: b.URL, APIKey: b.APIKey, KeepAlive: b.KeepAlive}
}

// Run implements Backend.
func (b *Genkit) Run(ctx context.Context, j Job) (*Output, error) {
	if j.Folder != "" || j.SaveSession || j.SessionID != "" || len(j.BuiltinTools) > 0 {
		return nil, errors.New("folder, session and builtinTools need an agent CLI backend (llm.backend claude-code or codex)")
	}
	protocol := APIProtocol(b.URL)
	plugins := []api.Plugin{&middleware.Middleware{}}
	provider := OpenAIProvider
	switch {
	case protocol == AnthropicProtocol && b.APIKey == "":
		return nil, fmt.Errorf("no API key is stored for Anthropic's API: run `%s auth login api`, "+
			"or use your Claude subscription with `%s settings set llm.backend claude-code`", product.Command, product.Command)
	case protocol == AnthropicProtocol && j.Effort != "":
		return nil, fmt.Errorf("effort %q isn't supported on Anthropic's API yet; leave it at default, or use an agent CLI backend (claude-code or codex)", j.Effort)
	case protocol == AnthropicProtocol:
		plugins = append(plugins, &anthropic.Anthropic{APIKey: b.APIKey})
		provider = AnthropicProvider
	case j.Effort != "" && !slices.Contains(LocalEfforts, j.Effort):
		return nil, fmt.Errorf("effort %q isn't one OpenAI-compatible models take (%s): Ollama knows no other reasoning_effort", j.Effort, strings.Join(LocalEfforts, ", "))
	default:
		server := b.Server()
		server.ReasoningEffort = j.Effort
		plugins = append(plugins, &compat_oai.OpenAICompatible{
			Provider: OpenAIProvider, BaseURL: server.BaseURL, APIKey: server.APIKey, Opts: server.requestOptions(),
		})
	}
	g := newGenkit(ctx, j, genkit.WithPlugins(plugins...))
	for _, t := range j.Tools {
		call := t.Call
		genkit.DefineTool(g, t.Name, t.Description,
			func(tc *ai.ToolContext, input any) (string, error) {
				args, err := toMap(input)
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
	id, err := APIModel(b.URL, req.Model, b.Model)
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
	out := &Output{Text: resp.Text()}
	if schema := outputSchema(req); schema != nil {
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
