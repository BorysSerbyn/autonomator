package serve

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"testing"
	"time"
)

type oldServe struct {
	mu      sync.Mutex
	conn    *Conn
	window  []note
	refuse  int
	fetched chan struct{}
}

func (o *oldServe) Dial() (io.ReadWriteCloser, error) {
	fromServer, toClient := io.Pipe()
	fromClient, toServer := io.Pipe()
	o.conn = NewConn(fromClient, toClient, MaxRequest)
	go func() {
		_ = o.conn.Send(message{Type: "hello", Hello: &Hello{App: app, BundleID: bundleID, Protocol: Protocol}})
		for {
			var req Request
			if o.conn.Receive(&req) != nil {
				return
			}
			o.mu.Lock()
			res := Response{ID: req.ID}
			if o.refuse > 0 {
				o.refuse--
				res.ExitCode, res.Error = 1, "the notifications file is locked"
			} else {
				res.Output, _ = json.Marshal(map[string]any{"notifications": o.window, "count": len(o.window)})
			}
			o.mu.Unlock()
			_ = o.conn.Send(message{Type: "response", Response: &res})
			o.fetched <- struct{}{}
		}
	}()
	return &stream{Reader: fromServer, toServer: toServer, end: func() { _ = toClient.Close(); _ = fromClient.Close() }}, nil
}

func (o *oldServe) set(window ...note) {
	o.mu.Lock()
	o.window = window
	o.mu.Unlock()
}

func fetched(t *testing.T, o *oldServe) {
	t.Helper()
	select {
	case <-o.fetched:
	case <-time.After(5 * time.Second):
		t.Fatal("no window fetched")
	}
}

func next(t *testing.T, c *Client[status, note]) message {
	t.Helper()
	select {
	case m := <-c.Events():
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
	}
	return message{}
}

func TestAnOldServesNotificationsComeAsTheNewOnes(t *testing.T) {
	o := &oldServe{refuse: 1, fetched: make(chan struct{}, 10)}
	o.set(note{ID: "a", Title: "standup failed"}, note{ID: "b", Title: "Ana asked"})
	c, err := dial(t, o, nil)
	if err != nil {
		t.Fatal(err)
	}
	fetched(t, o)
	_ = o.conn.Send(message{Type: "ping"})
	fetched(t, o)
	for _, id := range []string{"a", "b"} {
		if m := next(t, c); m.Type != "notification" || !m.Replayed || m.Notification == nil || m.Notification.ID != id {
			t.Fatalf("replayed %s, before what came while it was fetched: %+v", id, m)
		}
	}
	if m := next(t, c); m.Type != "ping" {
		t.Fatalf("%+v", m)
	}
	o.set(note{ID: "a", Title: "standup failed"}, note{ID: "b", Title: "Ana asked (acknowledged)"}, note{ID: "c", Title: "PR reviewed"})
	_ = o.conn.Send(message{Type: "notification"})
	fetched(t, o)
	for _, want := range []note{{ID: "b", Title: "Ana asked (acknowledged)"}, {ID: "c", Title: "PR reviewed"}} {
		if m := next(t, c); m.Type != "notification" || m.Replayed || *m.Notification != want {
			t.Fatalf("live %s: %+v", want.ID, m)
		}
	}
	_ = o.conn.Send(message{Type: "ping"})
	if m := next(t, c); m.Type != "ping" {
		t.Fatalf("the bare signal, or an unchanged one, came through: %+v", m)
	}
	if res, err := c.Do(context.Background(), "status", nil); err != nil || res.ID == 0 {
		t.Fatalf("%v %+v", err, res)
	}
}
