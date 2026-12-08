package session

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

// A link's states.
const (
	Connected    = "connected"
	Unreachable  = "unreachable"
	Incompatible = "incompatible"
)

// State is a link's state as it changes; Client is the session while connected.
type State struct {
	State   string
	Problem string
	Hello   *wire.Hello
	Client  *Client
}

// Link keeps a session with a core open, reconnecting as it drops.
type Link struct {
	Transport  Transport
	OnState    func(State)
	OnMessage  func(wire.Message)
	Silence    time.Duration
	Check      time.Duration
	MinBackoff time.Duration
	MaxBackoff time.Duration
}

// NewLink is a link through t with a core's timings: unreachable after 45
// seconds without a word, retrying after 2 to 30 seconds.
func NewLink(t Transport, onState func(State), onMessage func(wire.Message)) *Link {
	return &Link{Transport: t, OnState: onState, OnMessage: onMessage,
		Silence: 45 * time.Second, Check: 5 * time.Second, MinBackoff: 2 * time.Second, MaxBackoff: 30 * time.Second}
}

// Run keeps the link until ctx ends: unreachable only when a fresh attempt
// fails, or it's silent too long.
func (l *Link) Run(ctx context.Context) {
	backoff := l.MinBackoff
	var last State
	report := func(s State) {
		if s.State == Connected || s.State != last.State || s.Problem != last.Problem {
			last = s
			l.OnState(s)
		}
	}
	for ctx.Err() == nil {
		var heard atomic.Int64
		c, err := Dial(ctx, l.Transport, func(m wire.Message) {
			heard.Store(time.Now().UnixNano())
			l.OnMessage(m)
		})
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			report(failed(err))
		default:
			started := time.Now()
			heard.Store(started.UnixNano())
			report(State{State: Connected, Hello: &c.Hello, Client: c})
			silent := l.follow(ctx, c, &heard)
			_ = c.Close()
			if ctx.Err() != nil {
				return
			}
			if silent {
				report(State{State: Unreachable, Problem: "no word from it for " + l.Silence.String()})
				continue
			}
			if time.Since(started) >= l.MaxBackoff {
				backoff = l.MinBackoff
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, l.MaxBackoff)
	}
}

func failed(err error) State {
	var incompatible *IncompatibleError
	var notReadOnly *NotReadOnlyError
	switch {
	case errors.As(err, &incompatible):
		return State{State: Incompatible, Problem: err.Error(), Hello: &incompatible.Hello}
	case errors.As(err, &notReadOnly):
		return State{State: Incompatible, Problem: err.Error(), Hello: &notReadOnly.Hello}
	}
	return State{State: Unreachable, Problem: err.Error()}
}

func (l *Link) follow(ctx context.Context, c *Client, heard *atomic.Int64) (silent bool) {
	check := time.NewTicker(l.Check)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-c.Done():
			return false
		case <-check.C:
			if time.Since(time.Unix(0, heard.Load())) > l.Silence {
				return true
			}
		}
	}
}
