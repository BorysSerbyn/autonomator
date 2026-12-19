package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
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

func (a *App) ConnectMCP(ctx context.Context) (want llm.MCPRegistration, connected []registry.Connected, err error) {
	if want, err = a.mcpRegistration(); err != nil {
		return want, nil, err
	}
	connected, err = registry.ConnectMCP(ctx, a.LLMEnv(), want)
	return want, connected, err
}

var errNeverServedMCP = errors.New("the " + product.Command + " daemon has never served MCP, so there's nothing to connect to yet: start it with `" + product.Command + " login-items start`")

func (a *App) mcpRegistration() (llm.MCPRegistration, error) {
	e, err := mcp.ReadEndpoint(a.Layout.MCPEndpoint())
	if errors.Is(err, fs.ErrNotExist) {
		return llm.MCPRegistration{}, errNeverServedMCP
	}
	if err != nil {
		return llm.MCPRegistration{}, err
	}
	return llm.AppMCPServer(e.URL, a.Layout.Config())
}

func (a *App) planUsageUnread() (why string, installed, ok bool, err error) {
	b, err := a.Backend()
	if err != nil || b.Usage().Kind() != usage.KindPlan {
		return "", false, false, err
	}
	plan, err := usage.LoadPlan(a.Layout.PlanUsage())
	if err != nil || !plan.CantRead() {
		return "", false, false, err
	}
	format, err := claudecode.StatusLine(a.LLMEnv())
	if err != nil {
		return "", false, false, nil
	}
	installed, err = statusline.Installed(format)
	return plan.TryError, installed, err == nil, err
}
