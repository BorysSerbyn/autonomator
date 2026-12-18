package remote

import (
	"context"
	"io"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type Heard struct {
	Message
	Problem string `json:"problem,omitempty"`
}

var published = []string{"status", "rows", "replay", "notification"}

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
		func(s LinkState) { say(Heard{Message: Message{Type: s.State, Hello: s.Hello}, Problem: s.Problem}) },
		func(m Message) {
			if slices.Contains(published, m.Type) {
				say(Heard{Message: m})
			}
		}).Run(ctx)
	return failed
}
