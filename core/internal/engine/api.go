package engine

import (
	"context"
	"errors"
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

// The api backend's keys, one per protocol.
const (
	AnthropicKey   = "anthropic-api-key"
	LocalKey       = "local-api-key"
	formerLocalKey = "openai-compat-api-key"
)

func apiSignIn(protocol string) SignIn {
	if protocol == agent.AnthropicProtocol {
		return SignIn{Name: agent.APIBackend, Kind: "api-key", Secrets: []Secret{{Key: AnthropicKey, Label: "your Anthropic API key"}}}
	}
	return SignIn{Name: agent.APIBackend, Kind: "api-key", Optional: true,
		Secrets: []Secret{{Key: LocalKey, Former: []string{formerLocalKey}, Label: "the model API's key"}}}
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
	if g.APIKey, _, err = a.Stored(apiSignIn(agent.APIProtocol(g.URL)).Secrets[0]); err != nil {
		return agent.Genkit{}, fmt.Errorf("can't read the model API's key: %w", err)
	}
	return g, nil
}

func newAPI(a *App) (agent.Backend, error) {
	g, p, _ := a.apiServer()
	switch {
	case p != nil && p.Fix != "":
		return nil, fmt.Errorf("%s: `%s`", p.Text, p.Fix)
	case p != nil:
		return nil, errors.New(p.Text)
	}
	return &g, nil
}

func (a *App) apiServer() (g agent.Genkit, p *Problem, signIn string) {
	g, err := a.API()
	switch {
	case err != nil:
		return g, &Problem{Text: err.Error()}, ""
	case agent.APIProtocol(g.URL) == agent.AnthropicProtocol && g.APIKey == "":
		return g, &Problem{Text: "no API key is stored for Anthropic's API", Fix: product.Command + " auth login " + agent.APIBackend}, agent.APIBackend
	case agent.APIProtocol(g.URL) == agent.AnthropicProtocol:
		return g, nil, ""
	}
	if err := g.Server().CheckURL(); err != nil {
		return g, &Problem{Text: "llm.api.url can't be used: " + err.Error(), Fix: product.Command + " settings set " + APIURLSetting + " <url>"}, ""
	}
	return g, nil, ""
}

func apiReady(a *App) (string, string) {
	if _, p, signIn := a.apiServer(); p != nil {
		return p.Text, signIn
	}
	return "", ""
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
	g, p, _ := a.apiServer()
	if p != nil {
		return p
	}
	if _, err := agent.APIModel(g.URL, model, g.Model); err != nil {
		return &Problem{Text: err.Error(), Fix: product.Command + " settings set " + APIModelSetting + " <model>"}
	}
	return nil
}

func apiReachModel(ctx context.Context, a *App, model string) *Problem {
	g, p, _ := a.apiServer()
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
