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

const PingsPortSetting = "pings.port"

func pingKey(name string) string { return "ping/" + name }

func onPings(on *hooks.On) bool { return on != nil && on.Stream == pings.Stream.Name }

func (n *automation) listensForPings() bool {
	act := n.action.Load()
	return act != nil && act.c.Enabled && onPings(act.x.On)
}

func (a *App) pingsPort() int {
	if vals, err := a.Settings(); err == nil {
		return vals.Int(PingsPortSetting)
	}
	s, _ := settings.Lookup(PingsPortSetting)
	return s.Default.(int)
}

func (a *App) keepPingID(x *Automation) *problem.Problem {
	if !onPings(x.On) {
		return nil
	}
	_, err := a.Plugins.Secrets.Get(pingKey(x.Name()))
	if errors.Is(err, secrets.ErrNotFound) {
		err = a.Plugins.Secrets.Set(pingKey(x.Name()), pings.NewID())
	}
	if err != nil {
		return &problem.Problem{On: x, What: said.T(x.Name()+": its ping URL can't be kept: ", said.TextOf(err)), Severity: problem.Error}
	}
	return nil
}

func (a *App) PingURL(x *Automation) (string, error) {
	if !onPings(x.On) || !a.hearsBuiltIn(pings.Stream.Name) {
		return "", nil
	}
	id, err := a.Plugins.Secrets.Get(pingKey(x.Name()))
	if err != nil {
		return "", said.Errorf("its ping URL can't be read: %v", err)
	}
	return pings.URL(a.pingsPort(), id), nil
}
