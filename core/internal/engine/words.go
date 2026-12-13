package engine

import (
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
)

func templateKind(h hooks.Hook) string {
	switch {
	case h.On != nil:
		return "hook"
	case h.Program != nil:
		return "program"
	}
	return "routine"
}

func (l Layout) Automations() string { return l.in("automations") }

func (l Layout) HookLock(hook string) string {
	return filepath.Join(l.Locks(), "routine-"+hook+".lock")
}

func ErrOnEventsFromAFile() error { return said.Err("on-events-from-a-file") }

const (
	StepTemplates  = "templates"
	StepBackend    = "backend"
	StepFix        = "routine"
	StepSignIn     = "sign-in"
	StepTurnOn     = "turn-on"
	StepUsage      = "usage"
	StepMCP        = "mcp"
	StepApp        = "app"
	StepPermission = "permission"
	StepData       = "data"
)
