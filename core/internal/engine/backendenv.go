package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (a *App) LLMEnv() llm.Env { return llm.Env{Secrets: a.Plugins.Secrets} }

func AdoptLoginPath(configPath string, resolve bool) error {
	return sysenv.UseSavedLoginShellPath(LayoutOf(configPath).LoginPath(), resolve)
}
