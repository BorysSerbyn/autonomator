package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// The api backend's settings.
const (
	APIURLSetting       = "llm.api.url"
	APIModelSetting     = "llm.api.model"
	APIKeepAliveSetting = "llm.api.keep-alive"
)

// APIKey is the secret-store key of the api backend's key.
const APIKey = "api-key"

// The keys of the backends api replaced (claude-api's, local's and its former one), still read for the protocol
// each spoke.
const (
	AnthropicKey   = "anthropic-api-key"
	LocalKey       = "local-api-key"
	formerLocalKey = "openai-compat-api-key"
)

func apiSecret(protocol string) Secret {
	s := Secret{Key: APIKey, Label: "the model API's key", Former: []string{LocalKey, formerLocalKey}}
	if protocol == agent.AnthropicProtocol {
		s.Label, s.Former = "your Anthropic API key", []string{AnthropicKey}
	}
	return s
}

// API is the api backend as the settings and the stored key make it.
func (a *App) API() (agent.Genkit, error) {
	vals, err := a.Settings()
	if err != nil {
		return agent.Genkit{}, err
	}
	g := agent.Genkit{URL: vals.String(APIURLSetting), Model: vals.String(APIModelSetting), KeepAlive: vals.String(APIKeepAliveSetting)}
	if g.KeepAlive != "" {
		d, err := time.ParseDuration(g.KeepAlive)
		if err != nil || d < 0 {
			return agent.Genkit{}, fmt.Errorf("%s %q: want a duration like 1m (0 unloads after each request), or empty: `%s settings set %s 1m`",
				APIKeepAliveSetting, g.KeepAlive, product.Command, APIKeepAliveSetting)
		}
		g.KeepAlive = d.String()
	}
	if g.APIKey, _, err = a.Stored(apiSecret(agent.APIProtocol(g.URL))); err != nil {
		return agent.Genkit{}, fmt.Errorf("can't read the model API's key: %w", err)
	}
	return g, nil
}

func newAPI(a *App) (agent.Backend, error) {
	g, err := a.API()
	return &g, err
}

func (a *App) apiServer() (agent.Genkit, *Problem) {
	g, err := a.API()
	if err != nil {
		return g, &Problem{Text: err.Error()}
	}
	if agent.APIProtocol(g.URL) == agent.AnthropicProtocol {
		if g.APIKey == "" {
			return g, &Problem{Text: "no API key is stored for Anthropic's API", Fix: product.Command + " auth login " + agent.APIBackend}
		}
		return g, nil
	}
	if err := g.Server().CheckURL(); err != nil {
		return g, &Problem{Text: fmt.Sprintf("llm.api.url %q can't be used: %v", g.URL, err), Fix: product.Command + " settings set " + APIURLSetting + " <url>"}
	}
	return g, nil
}

func apiReady(a *App) (string, string) {
	g, p := a.apiServer()
	switch {
	case p == nil:
		return "", ""
	case agent.APIProtocol(g.URL) == agent.AnthropicProtocol && g.APIKey == "":
		return p.Text, agent.APIBackend
	}
	return p.Text, ""
}

func apiAgentModel(a *App, model string) (string, error) {
	g, err := a.API()
	if err != nil {
		return "", err
	}
	return agent.APIModel(g.URL, model, g.Model)
}

func apiModelProblem(a *App, model string) *Problem {
	if model == "" {
		return nil
	}
	g, p := a.apiServer()
	if p != nil {
		return p
	}
	if _, err := agent.APIModel(g.URL, model, g.Model); err != nil {
		return &Problem{Text: err.Error(), Fix: product.Command + " settings set " + APIModelSetting + " <model>"}
	}
	return nil
}

func apiReachModel(ctx context.Context, a *App, model string) *Problem {
	g, p := a.apiServer()
	if p != nil || agent.APIProtocol(g.URL) == agent.AnthropicProtocol {
		return nil
	}
	id, err := agent.APIModel(g.URL, model, g.Model)
	if err != nil {
		return nil
	}
	if err := g.Server().Probe(ctx, id); err != nil {
		return &Problem{Text: "it runs on " + id + ", but " + err.Error()}
	}
	return nil
}

func apiPriced(a *App) bool {
	g, err := a.API()
	return err == nil && agent.APIProtocol(g.URL) == agent.AnthropicProtocol
}
