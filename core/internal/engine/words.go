package engine

import (
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
)

func templateKind(h hooks.Definition) string {
	switch {
	case h.On != nil:
		return "hook"
	case h.Program != nil:
		return "program"
	}
	return "routine"
}

const automationsDir = "automations"

func (l Layout) Automations() string { return l.in(automationsDir) }

func (l Layout) HookLock(hook string) string {
	return filepath.Join(l.Locks(), "routine-"+hook+".lock")
}

const (
	StepTemplates  = "templates"
	StepBackend    = "backend"
	StepFix        = "fix"
	StepSignIn     = "sign-in"
	StepTurnOn     = "turn-on"
	StepUsage      = "usage"
	StepMCP        = "mcp"
	StepApp        = "app"
	StepPermission = "permission"
	StepData       = "data"
)
