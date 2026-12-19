package engine

import (
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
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

func (a *App) keepPingID(name string, on *hooks.On) error {
	if !onPings(on) {
		return nil
	}
	_, err := a.Plugins.Secrets.Get(pingKey(name))
	if !errors.Is(err, secrets.ErrNotFound) {
		return err
	}
	return a.Plugins.Secrets.Set(pingKey(name), pings.NewID())
}

func (a *App) PingURL(x *Automation) (string, error) {
	if !onPings(x.On) || !a.hearsBuiltIn(pings.Stream.Name) {
		return "", nil
	}
	id, err := a.Plugins.Secrets.Get(pingKey(x.Name()))
	if err != nil {
		return "", said.Errorf("its ping URL can't be read (%v): updating it from its file makes one (`%s`)", err, said.Cmd(Hooks.Name(), "update", x.Name(), "--from", "<file>"))
	}
	return pings.URL(a.pingsPort(), id), nil
}
