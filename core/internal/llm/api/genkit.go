package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"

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

func (b *Genkit) runsOn(model string) (string, error) {
	if id := cmp.Or(model, b.Model); id != "" {
		return id, nil
	}
	return "", errNoModel{b.Connected}
}

type errNoModel struct{ on string }

func (e errNoModel) Error() string { return "no model is chosen for " + e.on }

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
		return nil, errors.New("a folder, a session and built-in tools need Claude Code or Codex")
	}
	if err := llm.CheckEffort(b.Connected, able{on: b}, j.Effort); err != nil {
		return nil, err
	}
	protocol := Protocol(b.URL)
	plugins := []api.Plugin{&middleware.Middleware{}}
	provider := llm.OpenAIProvider
	var compatible *compat_oai.OpenAICompatible
	switch protocol {
	case AnthropicProtocol:
		plugins = append(plugins, &anthropic.Anthropic{APIKey: b.APIKey})
		provider = llm.AnthropicProvider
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
	id, err := b.runsOn(j.Model)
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
			err = b.Server().plainError(err)
		}
		return &llm.Output{Model: id}, err
	}
	out := &llm.Output{Model: id, Text: resp.Text(), Unfinished: unfinished(resp)}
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
			cost, priced := apiCost(id, u.InputTokens, u.OutputTokens, u.CachedContentTokens, u.CacheWriteTokens)
			out.CostUSD, out.Unpriced = cost, !priced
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
	g, setting := Genkit{Connection: b.to, Connected: b.name}, settings.OfProvider(b.name, KeepAliveField)
	g.Context = g.holds()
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
		return Genkit{}, &llm.Problem{Text: said.T(err.Error()), Fix: said.T(said.Cmd("settings", "set", settings.OfProvider(b.name, URLField), "<url>"))}, ""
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

func (b *backend) Served(ctx context.Context, named ...string) llm.Served {
	g, err := b.load()
	if err != nil {
		return llm.Served{Problem: err.Error()}
	}
	return g.Server().Served(ctx, named...)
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
	is := llm.Info{RunsOn: runsOn(b.to), DefaultModel: settings.OfProvider(b.name, ModelField)}
	if Protocol(b.to.URL) == AnthropicProtocol {
		is.Description, is.Fields, is.Ignores = "Anthropic's API with your key, paid per token", anyAPIsFields, serversFields
		return is
	}
	is.Description, is.Fields, is.Ignores = "An OpenAI-compatible server, hosted or your own", Fields, usage.BudgetFields
	is.NoLimit, is.Experimental = "Its runs have no list price, so there's no budget to set.", true
	return is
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
	ip, _ := netip.ParseAddr(u.Hostname())
	return u.Hostname() == "localhost" || ip.IsLoopback()
}

func (b *backend) Ready() (said.Text, string) {
	if _, p, signIn := b.server(); p != nil {
		return p.Text, signIn
	}
	return said.Text{}, ""
}

type able struct {
	llm.AbleToRunAll
	on *Genkit
}

func (b *backend) Able() llm.Able {
	on := &Genkit{Connection: b.to, Connected: b.name}
	on.Context = on.holds()
	return able{on: on}
}

func (a able) ContextSize() int { return a.on.ContextSize() }

func (a able) RunsOn(model string) (string, error) { return a.on.runsOn(model) }

func (a able) IsAnAgent() bool { return false }

func (a able) Efforts() []string {
	if Protocol(a.on.URL) == AnthropicProtocol {
		return nil
	}
	return OpenAIEfforts
}

func (b *Genkit) holds() int { return cmp.Or(b.Context, knownContext(b.URL, b.Model)) }

func (b *backend) Usage() usage.Meter {
	if Protocol(b.to.URL) == AnthropicProtocol {
		return usage.BudgetMeter{}
	}
	return usage.NoMeter{}
}

func (b *backend) Keys() []llm.Key { return []llm.Key{b.to.Key(b.name)} }

type price struct{ in, out, cacheRead float64 }

const cacheWriteFactor = 1.25

var dated = regexp.MustCompile(`-20\d{6}$`)

var prices = map[string]price{
	"claude-fable-5-2":  {in: 8, out: 40, cacheRead: 0.20},
	"claude-fable-5-1":  {in: 10, out: 50, cacheRead: 0.25},
	"claude-opus-5-6":   {in: 4, out: 20, cacheRead: 0.20},
	"claude-sonnet-5-6": {in: 2, out: 10, cacheRead: 0.10},
	"claude-opus-5-5":   {in: 4, out: 20, cacheRead: 0.20},
	"claude-sonnet-5-5": {in: 2, out: 10, cacheRead: 0.10},
	"claude-haiku-5-5":  {in: 0.10, out: 0.50},
}

func apiCost(model string, input, output, cacheRead, cacheWrite int) (cost float64, ok bool) {
	p, ok := prices[dated.ReplaceAllString(strings.TrimPrefix(model, "anthropic/"), "")]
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
