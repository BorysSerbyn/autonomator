package engine

import (
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func pingKey(name string) string { return "ping/" + name }

func onPings(on *hooks.On) bool { return on != nil && on.Stream == pings.Stream.Name }

func (a *App) pingsPort() int {
	if vals, err := a.Settings(); err == nil && vals.Int(settings.PingsPort) != 0 {
		return vals.Int(settings.PingsPort)
	}
	return pings.PortOf(a.Layout.Config())
}

func (a *App) pingID(x *Automation) (string, *problem.Problem) {
	if !onPings(x.On) {
		return "", nil
	}
	id, err := a.Plugins.Secrets.Get(pingKey(x.Name()))
	if errors.Is(err, secrets.ErrNotFound) {
		id = pings.NewID()
		err = a.Plugins.Secrets.Set(pingKey(x.Name()), id)
	}
	if err != nil {
		return "", &problem.Problem{On: x, What: said.T(x.Name()+": its ping URL can't be kept: ", said.TextOf(err)), Severity: problem.Error}
	}
	return id, nil
}

func (a *App) pingURL(n *automation) string {
	def := n.def.Load()
	if def == nil || def.pingID == "" || !a.hearsBuiltIn(pings.Stream.Name) {
		return ""
	}
	return pings.URL(a.pingsPort(), def.pingID)
}
