package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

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
	enc := json.NewEncoder(w)
	started, n := time.Now().UnixNano(), 0
	var failed error
	say := func(h Heard) {
		if failed != nil {
			return
		}
		n++
		if failed = enc.Encode(event{ID: fmt.Sprintf("%d-%d", started, n), Type: h.Type, Data: h}); failed != nil {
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

type event struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data Heard  `json:"data"`
}
