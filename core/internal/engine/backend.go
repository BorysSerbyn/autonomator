package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
)

// LLMEnv is what the model backends read from the app.
func (a *App) LLMEnv() llm.Env {
	return llm.Env{
		ReadSettings: a.Settings, Secrets: a.Connector.Secrets,
		CLIVersions: a.Layout.CLIVersions(), LoginPath: a.Layout.LoginPath(), StatusLine: a.Layout.StatusLine(),
		SaveLoginPath: func(path string) error { return saveLoginPath(path) },
	}
}

// Backend is the model backend the llm.backend setting chooses.
func (a *App) Backend() (llm.Backend, error) { return registry.Select(a.LLMEnv()) }

// BackendReady is the configured backend and whether it can run routines.
func (a *App) BackendReady() (llm.State, error) {
	b, err := a.Backend()
	if err != nil {
		return llm.State{}, err
	}
	return llm.StateOf(b), nil
}

// NoModel is why nothing can run on a model: llm.backend is none (nil otherwise).
func (a *App) NoModel() *Problem {
	if b, err := a.Backend(); err == nil && b.Name() == llm.NoBackend {
		return problemOf(&llm.NoModel)
	}
	return nil
}

// problemOf is a backend's problem as a routine's.
func problemOf(p *llm.Problem) *Problem {
	if p == nil {
		return nil
	}
	return &Problem{Text: p.Text, Fix: p.Fix}
}
