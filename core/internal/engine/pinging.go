package engine

import (
	"context"
	"crypto/subtle"
	"io"
	"slices"
	"strconv"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) pinging() (streams.Run, bool) {
	a := g.current()
	if !a.hearsBuiltIn(pings.Stream.Name) || !slices.ContainsFunc(installed[*automation](g), (*automation).listensForPings) {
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
	kept := g.current().Plugins.Secrets
	for _, n := range installed[*automation](g) {
		if !n.listensForPings() {
			continue
		}
		if stored, err := kept.Get(pingKey(n.name)); err == nil && subtle.ConstantTimeCompare([]byte(stored), []byte(id)) == 1 {
			return n.name, true
		}
	}
	return "", false
}
