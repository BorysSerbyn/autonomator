package web

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
)

type hub struct {
	mu   sync.Mutex
	subs map[chan Core]struct{}
}

// Changed tells every open event stream that a core changed; a stream too
// far behind is ended, for its browser to open another.
func (s *Server) Changed(c keeper.Core) {
	v := view(c)
	s.events.mu.Lock()
	defer s.events.mu.Unlock()
	for ch := range s.events.subs {
		select {
		case ch <- v:
		default:
			delete(s.events.subs, ch)
			close(ch)
		}
	}
}

func (h *hub) subscribe() chan Core {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan Core]struct{}{}
	}
	ch := make(chan Core, 64)
	h.subs[ch] = struct{}{}
	return ch
}

func (h *hub) unsubscribe(ch chan Core) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
}

// stream sends a core event as a core's state or status changes, and a ping
// every Ping, while its session lasts.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	ch := s.events.subscribe()
	defer s.events.unsubscribe(ch)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(event string, v any) bool {
		b, _ := json.Marshal(v)
		_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		return err == nil && rc.Flush() == nil
	}
	ping := time.NewTicker(cmp.Or(s.Ping, 15*time.Second))
	defer ping.Stop()
	if !send("ping", struct{}{}) {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case c, ok := <-ch:
			if !ok || !send("core", c) {
				return
			}
		case <-ping.C:
			if _, _, ok := s.Sessions.Check(token(r)); !ok || !send("ping", struct{}{}) {
				return
			}
		}
	}
}
