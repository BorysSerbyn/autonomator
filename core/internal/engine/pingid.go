package engine

import (
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func pingKey(name string) string { return "ping/" + name }

func onPings(on *automations.On) bool { return on != nil && on.Stream == pings.Stream.Name }

func (a *App) pingsPort() int {
	if vals, err := a.Settings(); err == nil && vals.Int(settings.PingsPort) != 0 {
		return vals.Int(settings.PingsPort)
	}
	return pings.PortOf(a.Layout.Config())
}

func (a *App) pingID(name string) (string, *problem.Problem) {
	id, err := a.Plugins.Secrets.Get(pingKey(name))
	if errors.Is(err, secrets.ErrNotFound) {
		id = pings.NewID()
		err = a.Plugins.Secrets.Set(pingKey(name), id)
	}
	if err != nil {
		return "", &problem.Problem{What: said.T(name+": its ping URL can't be kept: ", said.TextOf(err)), Severity: problem.Error}
	}
	return id, nil
}

type pingKept struct {
	id     string
	unkept *problem.Problem
}

func (n *automation) pingID() string {
	if kept := n.ping.Load(); kept != nil {
		return kept.id
	}
	return ""
}

func (a *App) pingURL(n *automation) string {
	if n.pingID() == "" || !a.hearsBuiltIn(pings.Stream.Name) {
		return ""
	}
	return pings.URL(a.pingsPort(), n.pingID())
}
