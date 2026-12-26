package engine

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func pingKey(name string) string { return "ping/" + name }

func onPings(on *automations.On) bool { return on != nil && on.Stream == pings.Stream.Name }

func (a *App) pingsPort() int {
	if port := a.Settings().Int(settings.PingsPort); port != 0 {
		return port
	}
	return pings.PortOf(a.Layout.Config())
}

type pingKept struct {
	id     string
	unkept *problem.Problem
}

func readPing(n *automation) changing[*automation] {
	return func(_ context.Context, a *App, _ dispatch.Due) (ownChange[*automation], error) {
		if !n.onPings() || n.pingID() != "" {
			return nil, nil
		}
		var read pingKept
		id, err := a.Plugins.Secrets.Get(pingKey(n.name))
		switch {
		case errors.Is(err, secrets.ErrNotFound):
		case err != nil:
			read.unkept = &problem.Problem{What: said.T(n.name+": its ping URL can't be kept: ", said.TextOf(err)), Severity: problem.Error}
		default:
			read.id = id
		}
		return func(n *automation) (bool, error) { return holds(&n.ping, read), nil }, nil
	}
}

func readNewPing(n *automation) changing[*automation] {
	return func(ctx context.Context, a *App, d dispatch.Due) (ownChange[*automation], error) {
		if !n.awaitsPing() {
			return nil, nil
		}
		d.Again(pingReadAgain)
		return readPing(n)(ctx, a, d)
	}
}

func (n *automation) awaitsPing() bool {
	kept := n.ping.Load()
	return n.onPings() && (kept == nil || kept.id == "" && kept.unkept == nil)
}

func (n *automation) onPings() bool {
	def := n.definition.Load()
	return def != nil && onPings(def.On)
}

func (n *automation) ownSecrets() []string {
	if n.heardPings.Load() {
		return []string{pingKey(n.name)}
	}
	return nil
}

type pingAddresses struct {
	leafOfTheApp
	elements
}

func (*pingAddresses) Name() string                { return "ping addresses" }
func (n *pingAddresses) Key() string               { return n.Name() }
func (*pingAddresses) Verdict() statustree.Verdict { return statustree.JudgesNothing }

const (
	pingReadAgain = 2 * time.Second
	pingIDRetry   = 5 * time.Minute
)

func makePing(n *automation) func(a *App) task {
	return func(a *App) task {
		if n.ping.Load() == nil || !n.awaitsPing() {
			return task{}
		}
		return task{do: func(context.Context) error {
			if _, stored, err := secrets.Lookup(a.Plugins.Secrets, pingKey(n.name)); stored || err != nil {
				return err
			}
			return a.Plugins.Secrets.Set(pingKey(n.name), pings.NewID())
		}}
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
