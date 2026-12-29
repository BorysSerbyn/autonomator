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
	AnthropicProtocol = "anthropic"
	OpenAIProtocol    = "openai"
	AnthropicURL      = "https://api.anthropic.com"
	OllamaURL         = "http://localhost:11434/v1"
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

func (b *Genkit) runsOn(model string) (string, error) {
	prefix, id, prefixed := strings.Cut(model, "/")
	setting := Setting(b.Connected, ModelField)
	switch {
	case prefixed && id != "" && provider(Protocol(b.URL)) == prefix:
		return id, nil
	case b.Model != "":
		return b.Model, nil
	case model != "" && !prefixed:
		return model, nil
	case model == "":
		return "", said.Errorf("the prompt names no model, and %s isn't set: `%s`", setting, said.Cmd("settings", "set", setting, "<model>"))
	}
	return "", said.Errorf("its model %s isn't one %s serves, and %s isn't set: `%s` (the model it runs there)", model, b.URL, setting,
		said.Cmd("settings", "set", setting, "<model>"))
}

var OpenAIEfforts = []string{"none", "low", "medium", "high"}

type Genkit struct {
	Connection
	Connected, APIKey string
}

func (b *Genkit) ContextSize() int {
	if Protocol(b.URL) == AnthropicProtocol {
		return 0
	}
	return b.Context
}

func (b *Genkit) Name() string { return b.Connected }

func (b *Genkit) Server() OpenAICompat {
	return OpenAICompat{Connected: b.Connected, BaseURL: b.URL, APIKey: b.APIKey, KeepAlive: b.KeepAlive}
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
	id, err := b.runsOn(req.Model)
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

type backend struct {
	llm.Unsupported
	name string
	to   Connection
	env  llm.Env
}

func New(name string, to Connection, e llm.Env) llm.Backend {
	return &backend{name: name, to: to, env: e}
}

func (b *backend) load() (Genkit, error) {
	g, setting := Genkit{Connection: b.to, Connected: b.name}, Setting(b.name, KeepAliveField)
	if g.Context == 0 {
		g.Context = knownContext(g.URL, g.Model)
	}
	if g.KeepAlive != "" {
		d, err := time.ParseDuration(g.KeepAlive)
		if err != nil || d < 0 {
			return Genkit{}, fmt.Errorf("%s %q: want a duration like 1m (0 unloads after each request), or empty: `%s settings set %s 1m`",
				setting, g.KeepAlive, product.Command, setting)
		}
		g.KeepAlive = d.String()
	}
	var err error
	if g.APIKey, err = b.to.Key(b.name).Stored(b.env.Secrets); err != nil {
		return Genkit{}, fmt.Errorf("can't read the key of %s: %w", b.name, err)
	}
	return g, nil
}

func (b *backend) server() (g Genkit, p *llm.Problem, signIn string) {
	if err := (OpenAICompat{BaseURL: b.to.URL}).CheckURL(); err != nil {
		return Genkit{}, &llm.Problem{Text: said.T(err.Error()), Fix: said.T(said.Cmd("settings", "set", Setting(b.name, URLField), "<url>"))}, ""
	}
	g, err := b.load()
	switch {
	case err != nil:
		return g, &llm.Problem{Text: said.T(err.Error())}, ""
	case Protocol(g.URL) == AnthropicProtocol && g.APIKey == "":
		return g, &llm.Problem{Text: said.T("no API key is stored for Anthropic's API"), Fix: said.T(said.Cmd("auth", "login", b.name))}, b.name
	}
	return g, nil, ""
}

func (b *backend) Served(ctx context.Context) llm.Served {
	g, err := b.load()
	if err != nil {
		return llm.Served{Problem: err.Error()}
	}
	return g.Server().Served(ctx)
}

func (c OpenAICompat) Served(ctx context.Context) (s llm.Served) {
	var err error
	if s.Models, s.Listed, err = c.Models(ctx); err != nil {
		s.Problem = err.Error()
	}
	if needs := (*NeedsKeyError)(nil); errors.As(err, &needs) {
		s.NeedsKey, s.KeyRefused = true, needs.Refused
	}
	_, s.Unreachable = errors.AsType[*NoAnswerError](err)
	return s
}

func (OpenAICompat) Serves(ids []string, model string) bool {
	return slices.Contains(ids, model) || !strings.Contains(model, ":") && slices.Contains(ids, model+":latest")
}

func (b *backend) Name() string { return b.name }

func (b *backend) New() (llm.Runner, error) {
	g, p, _ := b.server()
	if p != nil {
		return nil, p.Err()
	}
	return &g, nil
}

func (b *backend) Info() llm.Info {
	model := Setting(b.name, ModelField)
	return llm.Info{RunsOn: runsOn(b.to), NoLimit: "Its runs have no list price, so there's no budget to set.", Settings: []string{Setting(b.name, URLField), model}, ModelProviders: []string{llm.AnthropicProvider, llm.OpenAIProvider},
		DefaultModel: model + ", which also runs every model not named for its protocol; else the prompt's own"}
}

func (b *backend) App() string {
	if !onThisComputer(b.to.URL) {
		return ""
	}
	return b.to.App
}

func onThisComputer(server string) bool {
	u, err := url.Parse(server)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}

func (b *backend) Ready() (said.Text, string) {
	if _, p, signIn := b.server(); p != nil {
		return p.Text, signIn
	}
	return said.Text{}, ""
}

type able struct {
	llm.AbleToRunAll
	on       *Genkit
	notReady bool
}

func (a able) ContextSize() int { return a.on.ContextSize() }

func (b *backend) Able() llm.Able {
	g, p, _ := b.server()
	if g.URL == "" {
		return llm.NotKnown{}
	}
	g.APIKey = ""
	return able{on: &g, notReady: p != nil}
}

func (a able) AgentModel(model string) (string, error) { return a.on.runsOn(model) }

func (a able) ModelProblem(model string) *llm.Problem {
	if model == "" || a.notReady {
		return nil
	}
	if _, err := a.AgentModel(model); err != nil {
		return &llm.Problem{Text: said.TextOf(err), Fix: said.T(said.Cmd("settings", "set", Setting(a.on.Connected, ModelField), "<model>"))}
	}
	return nil
}

func (b *backend) ReachModel(ctx context.Context, model string) *llm.Problem {
	g, p, _ := b.server()
	if p != nil || Protocol(g.URL) == AnthropicProtocol {
		return nil
	}
	id, err := g.runsOn(model)
	if err != nil {
		return nil
	}
	if err := g.Server().Probe(ctx, id); err != nil {
		return &llm.Problem{Text: said.T("it runs on " + id + ", but " + err.Error())}
	}
	return nil
}

func (b *backend) Usage() usage.Meter {
	if Protocol(b.to.URL) == AnthropicProtocol {
		return usage.BudgetMeter{}
	}
	return usage.NoMeter{}
}

func (b *backend) Keys() []llm.Key { return []llm.Key{b.to.Key(b.name)} }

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
