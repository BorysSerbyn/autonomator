package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/core/api"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/anthropic"
	"github.com/firebase/genkit/go/plugins/compat_oai"
	"github.com/firebase/genkit/go/plugins/middleware"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const (
	APIBackend        = "api"
	AnthropicProtocol = "anthropic"
	OpenAIProtocol    = "openai"
	AnthropicURL      = "https://api.anthropic.com"
)

func Protocol(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Hostname() == "api.anthropic.com" {
		return AnthropicProtocol
	}
	return OpenAIProtocol
}

func provider(protocol string) string {
	if protocol == AnthropicProtocol {
		return llm.AnthropicProvider
	}
	return llm.OpenAIProvider
}

func Model(serverURL, model, def string) (string, error) {
	prefix, id, prefixed := strings.Cut(model, "/")
	switch {
	case prefixed && id != "" && provider(Protocol(serverURL)) == prefix:
		return id, nil
	case def != "":
		return def, nil
	case model != "" && !prefixed:
		return model, nil
	case model == "":
		return "", said.Errorf("the prompt names no model, and llm.api.model isn't set: `%s`", said.Cmd("settings", "set", "llm.api.model", "<model>"))
	}
	return "", fmt.Errorf("its model %s isn't one %s serves, and llm.api.model isn't set: `%s settings set llm.api.model <model>` "+
		"(the model it runs there)", model, serverURL, product.Command)
}

var OpenAIEfforts = []string{"none", "low", "medium", "high"}

type Genkit struct {
	URL, APIKey, Model, KeepAlive string
	Context                       int
}

func (b *Genkit) ContextSize() int {
	if Protocol(b.URL) == AnthropicProtocol {
		return 0
	}
	return b.Context
}

func (b *Genkit) Name() string { return APIBackend }

func (b *Genkit) Server() OpenAICompat {
	return OpenAICompat{BaseURL: b.URL, APIKey: b.APIKey, KeepAlive: b.KeepAlive}
}

func (b *Genkit) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	if j.Folder != "" || j.SaveSession || j.SessionID != "" || len(j.BuiltinTools) > 0 {
		return nil, errors.New("folder, session and builtinTools need an agent CLI backend (llm.backend claude-code or codex)")
	}
	protocol := Protocol(b.URL)
	plugins := []api.Plugin{&middleware.Middleware{}}
	provider := llm.OpenAIProvider
	var compatible *compat_oai.OpenAICompatible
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
		compatible = &compat_oai.OpenAICompatible{
			Provider: llm.OpenAIProvider, BaseURL: server.BaseURL, APIKey: server.APIKey, Opts: server.requestOptions(),
		}
		plugins = append(plugins, compatible)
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
					return "Tool error: " + mcp.ResultText(out), nil
				}
				return mcp.ResultText(out), nil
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
	if compatible != nil && len(j.Tools) == 0 {
		genkit.RegisterAction(g, compatible.NewModel(id, keepsToSchema()))
	}
	if j.Instructions != "" {
		req.Messages = withSystemText(req.Messages, j.Instructions)
	}
	req.MaxTurns = j.MaxTurns
	req.Tools = nil
	for _, t := range j.Tools {
		req.Tools = append(req.Tools, t.Name)
	}
	if protocol == OpenAIProtocol {
		req.Use = append(req.Use, &ai.MiddlewareRef{Name: middleware.SoftToolErrors{}.Name()})
	}
	resp, err := genkit.GenerateWithRequest(ctx, g, req, nil, nil)
	if err != nil && (resp == nil || resp.FinishReason != ai.FinishReasonLength) {
		if protocol == OpenAIProtocol {
			return nil, b.Server().plainError(err)
		}
		return nil, err
	}
	out := &llm.Output{Text: resp.Text(), Unfinished: unfinished(resp)}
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
		if protocol == AnthropicProtocol {
			out.Model = req.Model
			out.CostUSD, out.Priced = apiCost(req.Model, u.InputTokens, u.OutputTokens, u.CachedContentTokens, u.CacheWriteTokens)
		}
	}
	return out, nil
}

func unfinished(resp *ai.ModelResponse) string {
	switch resp.FinishReason {
	case ai.FinishReasonLength:
		return "its model ran out of room"
	case ai.FinishReasonBlocked:
		return strings.TrimSuffix("its model refused to answer: "+resp.FinishMessage, ": ")
	case ai.FinishReasonAborted, ai.FinishReasonFailed, ai.FinishReasonInterrupted, ai.FinishReasonOther:
		return strings.TrimSuffix("its model stopped partway: "+resp.FinishMessage, ": ")
	}
	return ""
}

func keepsToSchema() ai.ModelOptions {
	opts := compat_oai.DefaultModelOptions()
	opts.Supports.Constrained = ai.ConstrainedSupportAll
	return opts
}

func withSystemText(msgs []*ai.Message, text string) []*ai.Message {
	for _, m := range msgs {
		if m.Role == ai.RoleSystem {
			m.Content = append(m.Content, ai.NewTextPart("\n\n"+text))
			return msgs
		}
	}
	return append([]*ai.Message{ai.NewSystemTextMessage(text)}, msgs...)
}

const (
	URLSetting       = "llm.api.url"
	ModelSetting     = "llm.api.model"
	KeepAliveSetting = "llm.api.keep-alive"
	AppSetting       = "llm.api.app"
	ContextSetting   = "llm.api.context"
	AnthropicKey     = "anthropic-api-key"
	LocalKey         = "local-api-key"
)

func KeyOf(protocol string) llm.Key {
	if protocol == AnthropicProtocol {
		return llm.Key{Name: APIBackend, Kind: "api-key", Key: AnthropicKey, Label: "your Anthropic API key"}
	}
	return llm.Key{Name: APIBackend, Kind: "api-key", Key: LocalKey, Label: "the model API's key", Optional: true}
}

type backend struct {
	llm.Unsupported
	env llm.Env
}

func New(e llm.Env) llm.Backend { return &backend{env: e} }

func Load(e llm.Env) (Genkit, error) {
	vals, err := e.Settings()
	if err != nil {
		return Genkit{}, err
	}
	g := Genkit{URL: vals.String(URLSetting), Model: vals.String(ModelSetting), KeepAlive: vals.String(KeepAliveSetting), Context: vals.Int(ContextSetting)}
	if g.Context == 0 {
		g.Context = knownContext(g.URL, g.Model)
	}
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

func (b *backend) server() (g Genkit, p *llm.Problem, signIn string) {
	g, err := Load(b.env)
	switch {
	case err != nil:
		return g, &llm.Problem{Text: said.T(err.Error())}, ""
	case Protocol(g.URL) == AnthropicProtocol && g.APIKey == "":
		return g, &llm.Problem{Text: said.T("no API key is stored for Anthropic's API"), Fix: said.T(said.Cmd("auth", "login", APIBackend))}, APIBackend
	case Protocol(g.URL) == AnthropicProtocol:
		return g, nil, ""
	}
	if err := g.Server().CheckURL(); err != nil {
		return g, &llm.Problem{Text: said.T("llm.api.url can't be used: " + err.Error()), Fix: said.T(said.Cmd("settings", "set", URLSetting, "<url>"))}, ""
	}
	return g, nil, ""
}

func (b *backend) Served(ctx context.Context) (s llm.Served) {
	g, err := Load(b.env)
	if err == nil {
		s.Models, s.Listed, err = g.Server().Models(ctx)
	}
	if err != nil {
		s.Problem = err.Error()
	}
	if needs := (*NeedsKeyError)(nil); errors.As(err, &needs) {
		s.NeedsKey, s.KeyRefused = true, needs.Refused
	}
	return s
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
	return llm.Info{Settings: []string{URLSetting, ModelSetting}, Optional: []string{AppSetting, ContextSetting}, ModelProviders: []string{llm.AnthropicProvider, llm.OpenAIProvider},
		DefaultModel: "llm.api.model, which also runs every model not named for llm.api.url's protocol; else the prompt's own"}
}

func (b *backend) App() string {
	vals, err := b.env.Settings()
	if err != nil || !onThisComputer(vals.String(URLSetting)) {
		return ""
	}
	return vals.String(AppSetting)
}

func onThisComputer(server string) bool {
	u, err := url.Parse(server)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}

func (b *backend) AgentModel(model string) (string, error) {
	g, err := Load(b.env)
	if err != nil {
		return "", err
	}
	return Model(g.URL, model, g.Model)
}

func (b *backend) Ready() (said.Text, string) {
	if _, p, signIn := b.server(); p != nil {
		return p.Text, signIn
	}
	return said.Text{}, ""
}

type able struct {
	llm.AbleToRunAll
	url, model string
	context    int
}

func (a able) ContextSize() int { return a.context }

func (b *backend) Able() llm.Able {
	g, p, _ := b.server()
	if p != nil {
		return llm.NotKnown{}
	}
	return able{url: g.URL, model: g.Model, context: g.ContextSize()}
}

func (a able) ModelProblem(model string) *llm.Problem {
	if model == "" {
		return nil
	}
	if _, err := Model(a.url, model, a.model); err != nil {
		return &llm.Problem{Text: said.T(err.Error()), Fix: said.T(said.Cmd("settings", "set", ModelSetting, "<model>"))}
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
		return &llm.Problem{Text: said.T("it runs on " + id + ", but " + err.Error())}
	}
	return nil
}

func (b *backend) Usage() usage.Meter {
	if g, err := Load(b.env); err == nil && Protocol(g.URL) == AnthropicProtocol {
		return usage.BudgetMeter{}
	}
	return usage.NoMeter{}
}

func (b *backend) Keys() []llm.Key {
	protocol, other := AnthropicProtocol, OpenAIProtocol
	if vals, err := b.env.Settings(); err == nil && Protocol(vals.String(URLSetting)) != AnthropicProtocol {
		protocol, other = other, protocol
	}
	unlisted := KeyOf(other)
	unlisted.Unlisted = true
	return []llm.Key{KeyOf(protocol), unlisted}
}

type price struct{ in, out, cacheRead float64 }

const cacheWriteFactor = 1.25

var prices = map[string]price{
	"claude-fable-5-2":  {in: 8, out: 40, cacheRead: 0.20},
	"claude-fable-5-1":  {in: 10, out: 50, cacheRead: 0.25},
	"claude-opus-5-5":   {in: 4, out: 20, cacheRead: 0.20},
	"claude-sonnet-5-5": {in: 2, out: 10, cacheRead: 0.10},
	"claude-haiku-5-5":  {in: 0.10, out: 0.50},
}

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
