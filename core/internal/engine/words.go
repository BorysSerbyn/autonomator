package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
)

func templateKind(h automations.Definition) string {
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
