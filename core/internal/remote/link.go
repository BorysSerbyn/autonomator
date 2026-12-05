package remote

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const silenceLimit = 45 * time.Second

// LinkState is a link's state, as it changes; Client is the session while connected.
type LinkState struct {
	State   runstatus.RemoteState
	Problem string
	Hello   *Hello
	Client  *Client
}

// Link keeps a session with a remote open, reconnecting as it drops.
type Link struct {
	transport  Transport
	onState    func(LinkState)
	onMessage  func(Message)
	now        func() time.Time
	slept      func(time.Time) bool
	check      time.Duration
	minBackoff time.Duration
	maxBackoff time.Duration
}

// NewLink is a link through t, reporting state changes and the remote's events.
func NewLink(t Transport, onState func(LinkState), onMessage func(Message)) *Link {
	return &Link{transport: t, onState: onState, onMessage: onMessage, now: time.Now, slept: sysenv.Slept,
		check: 5 * time.Second, minBackoff: 2 * time.Second, maxBackoff: 30 * time.Second}
}

// Run keeps the link until ctx ends: unreachable only when a fresh attempt fails, or it's silent too long.
func (l *Link) Run(ctx context.Context) {
	backoff := l.minBackoff
	var last LinkState
	report := func(s LinkState) {
		if s.State == runstatus.RemoteConnected || s.State != last.State || s.Problem != last.Problem {
			last = s
			l.onState(s)
		}
	}
	wait := func() bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, l.maxBackoff)
		return true
	}
	for ctx.Err() == nil {
		c, err := Dial(ctx, l.transport)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s := LinkState{State: runstatus.RemoteUnreachable, Problem: err.Error()}
			var incompatible *IncompatibleError
			if errors.As(err, &incompatible) {
				s = LinkState{State: runstatus.RemoteIncompatible, Problem: err.Error(), Hello: &incompatible.Theirs}
			}
			report(s)
			wait()
			continue
		}
		started, awake := l.now(), time.Now()
		report(LinkState{State: runstatus.RemoteConnected, Hello: &c.Hello, Client: c})
		silent := l.follow(ctx, c)
		_ = c.Close()
		switch {
		case ctx.Err() != nil:
			return
		case l.slept(awake):
			if r, ok := l.transport.(interface{ Reset() }); ok {
				r.Reset()
			}
		case silent:
			report(LinkState{State: runstatus.RemoteUnreachable, Problem: "no word from it for " + silenceLimit.String()})
		default:
			if l.now().Sub(started) >= l.maxBackoff {
				backoff = l.minBackoff
			}
			wait()
		}
	}
}

func (l *Link) follow(ctx context.Context, c *Client) (silent bool) {
	check := time.NewTicker(l.check)
	defer check.Stop()
	lastSeen, awake := l.now(), time.Now()
	for {
		select {
		case <-ctx.Done():
			return false
		case m, ok := <-c.Events():
			if !ok {
				return false
			}
			lastSeen = l.now()
			l.onMessage(m)
		case <-check.C:
			if l.slept(awake) {
				return false
			}
			awake = time.Now()
			if l.now().Sub(lastSeen) > silenceLimit {
				return true
			}
		}
	}
}
