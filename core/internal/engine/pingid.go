package engine

import (
	"context"
	"errors"
	"reflect"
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

func readPing(n *automation) mutating {
	return func(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
		if !n.onPings() || n.pingID() != "" && !byHand(d) {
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
		return []Mutation{&pingRead{node: n, read: read}}, nil
	}
}

type pingRead struct {
	node *automation
	read pingKept
}

func (r *pingRead) apply(*graph) (effect, error) {
	if was := r.node.ping.Swap(&r.read); was != nil && reflect.DeepEqual(*was, r.read) {
		return effect{}, nil
	}
	return changed(r.node), nil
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
func (*pingAddresses) Verdict() statustree.Verdict { return statustree.Verdict{} }

const pingIDRetry = 5 * time.Minute

func makePing(n *automation) acting {
	return func(_ context.Context, a *App, d dispatch.Due) error {
		if kept := n.ping.Load(); !n.onPings() || kept == nil || kept.id != "" || kept.unkept != nil {
			return nil
		}
		err := a.Plugins.Secrets.Set(pingKey(n.name), pings.NewID())
		if err != nil {
			d.Again(pingIDRetry)
		}
		return err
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
