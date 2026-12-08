package web

import (
	"cmp"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
)

type hub struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

// Changed tells every open change stream that a core changed; a stream too
// far behind is ended, for its browser to open another.
func (s *Server) Changed(c keeper.Core) {
	s.events.mu.Lock()
	defer s.events.mu.Unlock()
	for ch := range s.events.subs {
		select {
		case ch <- c.Name:
		default:
			delete(s.events.subs, ch)
			close(ch)
		}
	}
}

func (h *hub) subscribe() chan string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan string]struct{}{}
	}
	ch := make(chan string, 64)
	h.subs[ch] = struct{}{}
	return ch
}

func (h *hub) unsubscribe(ch chan string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
}

// stream says changed (with the core's name) as a core's state or status
// changes, for the page to reload, and pings every Ping, while its session lasts.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	ch := s.events.subscribe()
	defer s.events.unsubscribe(ch)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(event, data string) bool {
		_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
		return err == nil && rc.Flush() == nil
	}
	ping := time.NewTicker(cmp.Or(s.Ping, 15*time.Second))
	defer ping.Stop()
	if !send("ping", "") {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case c, ok := <-ch:
			if !ok || !send("changed", c) {
				return
			}
		case <-ping.C:
			if _, _, ok := s.Sessions.Check(token(r)); !ok || !send("ping", "") {
				return
			}
		}
	}
}
