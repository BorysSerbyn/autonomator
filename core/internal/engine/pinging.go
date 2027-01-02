package engine

import (
	"cmp"
	"context"
	"crypto/subtle"
	"io"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) pingListeners() []*automation {
	var out []*automation
	for n := range installed[*automation](g) {
		if n.pingID() != "" && n.listens() {
			out = append(out, n)
		}
	}
	return out
}

func (g *graph) pinging(n *pingAddresses) source {
	awaits := g.whoListens(n, pings.Stream.Name, func(of *automation) evaluating.Input[bool] {
		return evaluating.Of2(of.set, &of.ping, func(is automationSet, ping *pingKept) bool { return is.listens() && ping != nil && ping.id != "" })
	})
	installed := evaluating.State(state.PartOf((&dataFolder{}).Key(), whatIsThere), func() bool { return !g.app.hearsBuiltIn(pings.Stream.Name) })
	usual := pings.PortOf(g.app.Layout.Config())
	return reads(evaluating.Of3(awaits, installed, g.settings(), func(awaits []bool, installed bool, set settings.Values) (port int) {
		if !installed && slices.Contains(awaits, true) {
			port = cmp.Or(set.Int(settings.PingsPort), usual)
		}
		return port
	}), func(port int) streams.Lines {
		return func(ctx context.Context, _ string, w io.Writer) error {
			return pings.Serve(ctx, port, g.pinged, w, logf)
		}
	})
}

func (g *graph) pinged(id string) (string, bool) {
	for _, n := range g.pingListeners() {
		if subtle.ConstantTimeCompare([]byte(n.pingID()), []byte(id)) == 1 {
			return n.name, true
		}
	}
	return "", false
}
