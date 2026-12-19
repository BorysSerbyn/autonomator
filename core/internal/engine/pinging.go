package engine

import (
	"context"
	"crypto/subtle"
	"io"
	"strconv"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) pingListeners() []*automation {
	var out []*automation
	for _, n := range installed[*automation](g) {
		if def := n.def.Load(); def != nil && def.pingID != "" && n.assess().listens() {
			out = append(out, n)
		}
	}
	return out
}

func (g *graph) pinging() (streams.Run, bool) {
	a := g.current()
	if !a.hearsBuiltIn(pings.Stream.Name) || len(g.pingListeners()) == 0 {
		return streams.Run{}, false
	}
	port := a.pingsPort()
	s := pings.Stream
	s.Open = streams.Reading(func(ctx context.Context, _ string, w io.Writer) error {
		return pings.Serve(ctx, port, g.pinged, w, logf)
	})
	return streams.Run{Stream: s, Key: strconv.Itoa(port)}, true
}

func (g *graph) pinged(id string) (string, bool) {
	for _, n := range g.pingListeners() {
		if subtle.ConstantTimeCompare([]byte(n.def.Load().pingID), []byte(id)) == 1 {
			return n.name, true
		}
	}
	return "", false
}
