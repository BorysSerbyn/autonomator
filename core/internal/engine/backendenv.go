package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (a *App) LLMEnv() llm.Env {
	e := a.Layout.agentCLIs()
	e.Secrets = a.Plugins.Secrets
	return e
}

func (l Layout) agentCLIs() llm.Env {
	return llm.Env{CLIVersions: l.CLIVersions(), LoginPath: l.LoginPath(), StatusLine: l.StatusLine(),
		SaveLoginPath: func(path string) error { return saveLoginPath(path) }}
}

var saveLoginPath = sysenv.SaveLoginShellPath

func AdoptLoginPath(configPath string, resolve bool) error {
	return sysenv.UseSavedLoginShellPath(LayoutOf(configPath).LoginPath(), resolve)
}
