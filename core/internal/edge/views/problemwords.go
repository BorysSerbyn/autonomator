package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
)

func ScopeName(scope string) string {
	if scope == memory.Global {
		return "every " + edge.ClockNoun
	}
	return scope
}
