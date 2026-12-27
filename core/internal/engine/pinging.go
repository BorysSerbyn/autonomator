package engine

import (
	"context"
	"crypto/subtle"
	"io"
	"strconv"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) pingListeners() []*automation {
	var out []*automation
	for _, n := range installed[*automation](g) {
		if n.pingID() != "" && n.standing() == occurrence.Ready {
			out = append(out, n)
		}
	}
	return out
}

func (g *graph) pinging() (lines streams.Lines, key string, needed bool) {
	a := g.app
	if !a.hearsBuiltIn(pings.Stream.Name) || len(g.pingListeners()) == 0 {
		return nil, "", false
	}
	port := a.pingsPort()
	return func(ctx context.Context, _ string, w io.Writer) error {
		return pings.Serve(ctx, port, g.pinged, w, logf)
	}, strconv.Itoa(port), true
}

func (g *graph) pinged(id string) (string, bool) {
	for _, n := range g.pingListeners() {
		if subtle.ConstantTimeCompare([]byte(n.pingID()), []byte(id)) == 1 {
			return n.name, true
		}
	}
	return "", false
}

func (n *pingAddresses) whatItRunsOn() []statustree.Node {
	return append(heldBy(n, pings.Stream.Name).listeners(n.g), n)
}
