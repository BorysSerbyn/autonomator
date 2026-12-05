package remote

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const silenceLimit = 45 * time.Second

// LinkState is a link's state, as it changes.
type LinkState struct {
	State   runstatus.RemoteState
	Problem string
	Hello   *Hello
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
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(2*backoff, l.maxBackoff)
			continue
		}
		backoff = l.minBackoff
		report(LinkState{State: runstatus.RemoteConnected, Hello: &c.Hello})
		ended := l.follow(ctx, c)
		_ = c.Close()
		switch {
		case ctx.Err() != nil:
		case ended == silent:
			report(LinkState{State: runstatus.RemoteUnreachable, Problem: "no word from it for " + silenceLimit.String()})
		case ended == dropped:
			select {
			case <-ctx.Done():
			case <-time.After(l.minBackoff):
			}
		}
	}
}

type ending int

const (
	dropped ending = iota
	silent
	woke
)

func (l *Link) follow(ctx context.Context, c *Client) ending {
	check := time.NewTicker(l.check)
	defer check.Stop()
	lastSeen, lastCheck := l.now(), time.Now()
	for {
		select {
		case <-ctx.Done():
			return dropped
		case m, ok := <-c.Events():
			if !ok && l.slept(lastCheck) {
				return woke
			}
			if !ok {
				return dropped
			}
			lastSeen = l.now()
			l.onMessage(m)
		case <-check.C:
			if l.slept(lastCheck) {
				return woke
			}
			lastCheck = time.Now()
			if l.now().Sub(lastSeen) > silenceLimit {
				return silent
			}
		}
	}
}
