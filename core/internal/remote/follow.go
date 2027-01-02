package remote

import (
	"context"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/serve"
)

type Heard struct {
	Message
	Problem             string
	RefusedWithoutAgent bool
}

var published = []string{"status", "rows", "replay", "notification", "replaced"}

func Follow(ctx context.Context, t serve.Transport, otherApps bool, tell func(Heard)) {
	NewLink(t, otherApps,
		func(s LinkState) {
			tell(Heard{Message: Message{Type: s.State, Hello: s.Hello}, Problem: s.Problem, RefusedWithoutAgent: refusedWithoutAgent(s)})
		},
		func(m Message) {
			if slices.Contains(published, m.Type) {
				tell(Heard{Message: m})
			}
		}).Run(ctx)
}

func refusedWithoutAgent(s LinkState) bool {
	return s.State == serve.Unreachable && strings.Contains(s.Problem, "Permission denied (") && !hasAgent()
}
