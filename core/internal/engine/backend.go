package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func (a *App) Backend() (llm.Backend, error) {
	vals, err := a.settingsRead()
	if err != nil {
		return nil, err
	}
	return a.backendNamed(vals.String(settings.BackendSetting)), nil
}

func (a *App) backendNamed(name string) llm.Backend {
	if b, builtIn := registry.Get(name, a.LLMEnv()); builtIn {
		return b
	}
	to, why := a.connectionOf(name)
	if why != nil {
		return llm.NotSetUp(name, *why)
	}
	return registry.OverAnAPI(name, to, a.LLMEnv())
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
