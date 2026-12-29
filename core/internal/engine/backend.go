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
	e.ReadSettings, e.Secrets, e.KnownCLI = func() (settings.Values, error) { return a.Settings(), nil }, a.Plugins.Secrets, a.knownCLI()
	return e
}

func (l Layout) agentCLIs() llm.Env { return llm.Env{StatusLine: l.StatusLine()} }

const theBackend = "backend"

type knowsItsCLI interface{ knownCLI() *llm.InstalledCLI }

func (a *App) knownCLI() *llm.InstalledCLI {
	if a.graph != nil {
		if n, there := a.graph.exists.At(theBackend).(knowsItsCLI); there {
			return n.knownCLI()
		}
	}
	return nil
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

func AdoptLoginPath(configPath string, resolve bool) error {
	return sysenv.UseSavedLoginShellPath(LayoutOf(configPath).LoginPath(), resolve)
}

func statusLineMissing(b llm.Backend, e llm.Env) (bool, error) {
	if b.Usage().Kind() != usage.KindPlan {
		return false, nil
	}
	format, err := claudecode.StatusLine(e)
	if err != nil {
		return false, nil
	}
	installed, err := statusline.Installed(format)
	return err == nil && !installed, err
}
