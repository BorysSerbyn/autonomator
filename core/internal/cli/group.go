package cli

import "github.com/BorysSerbyn/autonomator/core/internal/engine"

type group struct {
	*engine.Group
	noun   string
	find   func(a *engine.App, name string) (*engine.Hook, error)
	lookup func(a *engine.App, name string) (*engine.Hook, error)
}

var (
	routineGroup = group{Group: engine.Routines, noun: "routine", find: (*engine.App).Find, lookup: (*engine.App).FindAny}
	hookGroup    = group{Group: engine.Hooks, noun: "hook", find: (*engine.App).FindHook, lookup: (*engine.App).FindHook}
)

func (g group) hook() bool { return g.Hooks() }
