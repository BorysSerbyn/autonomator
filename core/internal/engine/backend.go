package engine

import (
	"context"
	"fmt"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (a *App) LLMEnv() llm.Env {
	return llm.Env{
		ReadSettings: a.Settings, Secrets: a.Plugins.Secrets,
		CLIVersions: a.Layout.CLIVersions(), LoginPath: a.Layout.LoginPath(), StatusLine: a.Layout.StatusLine(),
		SaveLoginPath: func(path string) error { return saveLoginPath(path) },
	}
}

func (a *App) Backend() (llm.Backend, error) {
	if !a.perPass {
		return registry.Select(a.LLMEnv())
	}
	a.passMu.Lock()
	defer a.passMu.Unlock()
	if a.chosen == nil {
		b, err := registry.Select(a.LLMEnv())
		if err != nil {
			return nil, err
		}
		a.chosen = b
	}
	return a.chosen, nil
}

func (a *App) BackendReady() (llm.State, error) {
	b, err := a.Backend()
	if err != nil {
		return llm.State{}, err
	}
	return llm.StateOf(b), nil
}

func (a *App) NoModel() *problem.Problem {
	if b, err := a.Backend(); err == nil && b.Name() == llm.NoBackend {
		return problemOf(&llm.NoModel)
	}
	return nil
}

func problemOf(p *llm.Problem) *problem.Problem {
	if p == nil {
		return nil
	}
	return &problem.Problem{What: p.Text, Fix: p.Fix, Severity: problem.Error}
}

var saveLoginPath = sysenv.SaveLoginShellPath

func readLoginPath(_ context.Context, a *App) error {
	if err := saveLoginPath(a.Layout.LoginPath()); err != nil {
		return fmt.Errorf("%w (keeping %s)", err, os.Getenv("PATH"))
	}
	return nil
}

func AdoptLoginPath(configPath string, resolve bool) error {
	return sysenv.UseSavedLoginShellPath(LayoutOf(configPath).LoginPath(), resolve)
}

func (a *App) ConnectMCP(ctx context.Context) (command []string, connected []registry.Connected, err error) {
	if command, err = llm.MCPServeCommand(); err != nil {
		return nil, nil, err
	}
	connected, err = registry.ConnectMCP(ctx, a.LLMEnv(), command)
	return command, connected, err
}
