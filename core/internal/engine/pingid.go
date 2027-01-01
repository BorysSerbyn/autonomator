package engine

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func pingKey(name string) string { return "ping/" + name }

func onPings(on *automations.On) bool { return on != nil && on.Stream == pings.Stream.Name }

func (a *App) pingsPort() int { return a.pingsPortIn(a.Settings()) }

func (a *App) pingsPortIn(set settings.Values) int {
	if port := set.Int(settings.PingsPort); port != 0 {
		return port
	}
	return pings.PortOf(a.Layout.Config())
}

type pingKept struct {
	id     string
	unkept *problem.Problem
}

func (n *automation) readPing(_ context.Context, a *App, by sequencer.Fired) (ownChange[*automation], error) {
	if !n.onPings() || n.pingID() != "" {
		return nil, nil
	}
	var read pingKept
	id, err := a.Plugins.Secrets.Get(pingKey(n.name))
	switch {
	case errors.Is(err, secrets.ErrNotFound):
		by.Again(pingReadAgain)
	case err != nil:
		read.unkept = &problem.Problem{What: said.T(n.name+": its ping URL can't be kept: ", said.TextOf(err)), Severity: problem.Error}
	default:
		read.id = id
	}
	return func(n *automation) error { return n.ping.holds(read) }, nil
}

func (n *automation) awaitsPing() bool {
	return n.ping.Load().awaited(n.definition.Load())
}

func (kept *pingKept) awaited(def *automationDefinition) bool {
	return def.hearsPings() && (kept == nil || kept.id == "" && kept.unkept == nil)
}

func (n *automation) onPings() bool {
	return n.definition.Load().hearsPings()
}

func (x *automationDefinition) hearsPings() bool { return x != nil && onPings(x.On) }

func (n *automation) ownSecrets() []string {
	if n.heardPings.Load() != nil {
		return []string{pingKey(n.name)}
	}
	return nil
}

type pingAddresses struct {
	leafOfTheApp
	tending
}

func (*pingAddresses) Name() string  { return "ping addresses" }
func (n *pingAddresses) Key() string { return n.Name() }

const (
	pingReadAgain = 2 * time.Second
	pingIDRetry   = 5 * time.Minute
)

func makePing(n *automation) acting {
	return func(a *App) toOutside {
		if n.ping.Load() == nil || !n.awaitsPing() {
			return toOutside{}
		}
		return doing(func(context.Context) error {
			if _, stored, err := secrets.Lookup(a.Plugins.Secrets, pingKey(n.name)); stored || err != nil {
				return err
			}
			return a.Plugins.Secrets.Set(pingKey(n.name), pings.NewID())
		})
	}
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
