package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
)

const WindowCommand = "notifications window"

type window struct {
	ask     chan struct{}
	mu      sync.Mutex
	failing bool
	fetched bool
	sent    map[string]json.RawMessage
}

func (w *window) want() {
	select {
	case w.ask <- struct{}{}:
	default:
	}
}

func adapted(h Hello) Hello {
	if h.Revision < 2 {
		h.ReadOnlyKey = h.ReadOnly
	}
	return h
}

func (w *window) isFetched() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.fetched
}

func (w *window) heard(signal bool) (consumed bool) {
	w.mu.Lock()
	failing := w.failing
	w.mu.Unlock()
	if signal || failing {
		w.want()
	}
	return signal
}

func (c *Client[S, N]) followWindow() {
	w := c.window
	for {
		select {
		case <-c.done:
			return
		case <-w.ask:
		}
		w.mu.Lock()
		w.failing = true
		w.mu.Unlock()
		res, err := c.Do(context.Background(), WindowCommand, nil)
		if err == nil {
			err = res.Err()
		}
		var got struct {
			Notifications []json.RawMessage `json:"notifications"`
		}
		if err == nil {
			err = json.Unmarshal(res.Output, &got)
		}
		if err != nil {
			continue
		}
		c.mu.Lock()
		w.mu.Lock()
		msgs := upserts[S, N](w, got.Notifications)
		w.failing = false
		w.mu.Unlock()
		c.queue = append(c.queue, append(msgs, c.held...)...)
		c.held = nil
		c.mu.Unlock()
		c.signal()
	}
}

func upserts[S, N any](w *window, list []json.RawMessage) []Message[S, N] {
	replayed := !w.fetched
	w.fetched = true
	var out []Message[S, N]
	for _, raw := range list {
		var id struct {
			ID string `json:"id"`
		}
		var n N
		if json.Unmarshal(raw, &id) != nil || id.ID == "" || bytes.Equal(w.sent[id.ID], raw) || json.Unmarshal(raw, &n) != nil {
			continue
		}
		w.sent[id.ID] = raw
		out = append(out, Message[S, N]{Type: "notification", Notification: &n, Replayed: replayed})
	}
	return out
}
