package web

import (
	"cmp"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
)

type event struct{ name, core string }

type hub struct {
	mu   sync.Mutex
	subs map[chan event]struct{}
}

func (s *Server) Changed(c keeper.Core) { s.events.tell(event{"changed", c.Name}) }

func (s *Server) Evaluated(core string) { s.events.tell(event{"evaluated", core}) }

func (h *hub) tell(e event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
			delete(h.subs, ch)
			close(ch)
		}
	}
}

func (h *hub) subscribe() chan event {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan event]struct{}{}
	}
	ch := make(chan event, 64)
	h.subs[ch] = struct{}{}
	return ch
}

func (h *hub) unsubscribe(ch chan event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[ch]; ok {
		delete(h.subs, ch)
		close(ch)
	}
}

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
		case e, ok := <-ch:
			if !ok || !send(e.name, e.core) {
				return
			}
		case <-ping.C:
			if _, _, ok := s.Sessions.Check(token(r)); !ok || !send("ping", "") {
				return
			}
		}
	}
}
