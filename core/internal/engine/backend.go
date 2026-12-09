package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
)

func (a *App) LLMEnv() llm.Env {
	return llm.Env{
		ReadSettings: a.Settings, Secrets: a.Plugins.Secrets,
		CLIVersions: a.Layout.CLIVersions(), LoginPath: a.Layout.LoginPath(), StatusLine: a.Layout.StatusLine(),
		SaveLoginPath: func(path string) error { return saveLoginPath(path) },
	}
}

func (a *App) Backend() (llm.Backend, error) { return registry.Select(a.LLMEnv()) }

func (a *App) BackendReady() (llm.State, error) {
	b, err := a.Backend()
	if err != nil {
		return llm.State{}, err
	}
	return llm.StateOf(b), nil
}

func (a *App) NoModel() *Problem {
	if b, err := a.Backend(); err == nil && b.Name() == llm.NoBackend {
		return problemOf(&llm.NoModel)
	}
	return nil
}

func problemOf(p *llm.Problem) *Problem {
	if p == nil {
		return nil
	}
	return &Problem{Text: p.Text, Fix: p.Fix}
}
