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

const readingPings = "read the ping addresses"

func readPings(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	var ms []Mutation
	for _, n := range installed[*automation](a.graph) {
		if !n.onPings() || n.pingID() != "" && !byHand(d) {
			continue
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
		ms = append(ms, &pingRead{node: n, read: read})
	}
	return ms, nil
}

type pingRead struct {
	node *automation
	read pingKept
}

func (r *pingRead) apply(g *graph) (effect, error) {
	if was := r.node.ping.Swap(&r.read); was != nil && reflect.DeepEqual(*was, r.read) {
		return effect{}, nil
	}
	return changed(r.node, g.pingAddresses()), nil
}

func (n *automation) onPings() bool {
	def := n.definition.Load()
	return def != nil && onPings(def.On)
}

func (n *automation) ownSecrets() []string {
	trusted := n.trusted.Load()
	if n.onPings() || trusted != nil && trusted.Trigger != nil && trusted.Trigger.Stream == pings.Stream.Name {
		return []string{pingKey(n.name)}
	}
	return nil
}

type pingAddresses struct {
	kindless
	maker *Actuator
}

func (g *graph) pingAddresses() *pingAddresses {
	n, _ := known(g, &pingAddresses{})
	return n
}

func (*pingAddresses) Name() string                { return "ping addresses" }
func (n *pingAddresses) Key() string               { return n.Name() }
func (*pingAddresses) Verdict() statustree.Verdict { return statustree.Verdict{} }
func (n *pingAddresses) Below() []statustree.Node  { return brought(n.maker) }
func (n *pingAddresses) components() []hookOwner   { return []hookOwner{n.maker} }

const pingIDRetry = 5 * time.Minute

func (n *pingAddresses) bring(g *graph) {
	n.maker = g.actuator("make the ping addresses", changeTo(n), said.Text{}, func(_ context.Context, d dispatch.Due) error {
		err := g.makePingIDs()
		if err != nil {
			d.Again(pingIDRetry)
		}
		return err
	})
}

func (g *graph) makePingIDs() error {
	var failed error
	for _, n := range installed[*automation](g) {
		if kept := n.ping.Load(); n.onPings() && kept != nil && kept.id == "" && kept.unkept == nil {
			failed = errors.Join(failed, g.app.Plugins.Secrets.Set(pingKey(n.name), pings.NewID()))
		}
	}
	return failed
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
