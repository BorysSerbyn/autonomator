package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func (a *App) LLMEnv() llm.Env {
	e := a.Layout.agentCLIs()
	e.ReadSettings, e.Secrets = func() (settings.Values, error) { return a.Settings(), nil }, a.Plugins.Secrets
	return e
}

func (l Layout) agentCLIs() llm.Env {
	return llm.Env{CLIVersions: l.CLIVersions(), LoginPath: l.LoginPath(), StatusLine: l.StatusLine(),
		SaveLoginPath: func(path string) error { return saveLoginPath(path) }}
}

func (a *App) Backend() (llm.Backend, error) { return registry.Select(a.LLMEnv()) }

func (a *App) backendChosen() (bool, error) {
	vals, err := a.settingsRead()
	if err != nil {
		return false, err
	}
	set, err := vals.Get("llm.backend")
	return err == nil && !set.IsDefault, err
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

func AdoptLoginPath(configPath string, resolve bool) error {
	return sysenv.UseSavedLoginShellPath(LayoutOf(configPath).LoginPath(), resolve)
}

func (a *App) statusLineMissing() (bool, error) {
	b, err := a.Backend()
	if err != nil || b.Usage().Kind() != usage.KindPlan {
		return false, err
	}
	format, err := claudecode.StatusLine(a.Layout.agentCLIs())
	if err != nil {
		return false, nil
	}
	installed, err := statusline.Installed(format)
	return err == nil && !installed, err
}
