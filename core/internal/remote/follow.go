package remote

import (
	"context"
	"io"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type Heard struct {
	Message
	Problem             string `json:"problem,omitempty"`
	RefusedWithoutAgent bool   `json:"refusedWithoutAgent,omitempty"`
}

var published = []string{"status", "rows", "replay", "notification", "replaced"}

func Follow(ctx context.Context, w io.Writer, t serve.Transport, otherApps bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	events := streams.NewEmitter(w)
	var failed error
	say := func(h Heard) {
		if failed != nil {
			return
		}
		if failed = events.Emit(h.Type, h); failed != nil {
			cancel()
		}
	}
	NewLink(t, otherApps,
		func(s LinkState) {
			say(Heard{Message: Message{Type: s.State, Hello: s.Hello}, Problem: s.Problem, RefusedWithoutAgent: refusedWithoutAgent(s)})
		},
		func(m Message) {
			if slices.Contains(published, m.Type) {
				say(Heard{Message: m})
			}
		}).Run(ctx)
	return failed
}

func refusedWithoutAgent(s LinkState) bool {
	return s.State == serve.Unreachable && strings.Contains(s.Problem, "Permission denied (") && !hasAgent()
}
