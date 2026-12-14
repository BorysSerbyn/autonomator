package serve

import (
	"context"
	"errors"
	"time"
)

const (
	Connected    = "connected"
	Unreachable  = "unreachable"
	Incompatible = "incompatible"
)

type LinkState[S any] struct {
	State   string
	Problem string
	Hello   *Hello
	Client  *Client[S]
}

type Link[S any] struct {
	Transport  Transport
	Accept     func(Hello) error
	OnState    func(LinkState[S])
	OnMessage  func(Message[S])
	Now        func() time.Time
	Slept      func(since time.Time) bool
	Silence    time.Duration
	Check      time.Duration
	MinBackoff time.Duration
	MaxBackoff time.Duration
}

func NewLink[S any](t Transport, accept func(Hello) error, onState func(LinkState[S]), onMessage func(Message[S])) *Link[S] {
	return &Link[S]{Transport: t, Accept: accept, OnState: onState, OnMessage: onMessage, Now: time.Now,
		Slept: func(time.Time) bool { return false }, Silence: 45 * time.Second, Check: 5 * time.Second,
		MinBackoff: 2 * time.Second, MaxBackoff: 30 * time.Second}
}

func (l *Link[S]) Run(ctx context.Context) {
	backoff := l.MinBackoff
	var last LinkState[S]
	report := func(s LinkState[S]) {
		if s.State == Connected || s.State != last.State || s.Problem != last.Problem {
			last = s
			l.OnState(s)
		}
	}
	wait := func() bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, l.MaxBackoff)
		return true
	}
	for ctx.Err() == nil {
		c, err := Dial[S](ctx, l.Transport, l.Accept)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			report(failed[S](err))
			wait()
			continue
		}
		started, awake := l.Now(), time.Now()
		report(LinkState[S]{State: Connected, Hello: &c.Hello, Client: c})
		silent := l.follow(ctx, c, started)
		_ = c.Close()
		switch {
		case ctx.Err() != nil:
			return
		case l.Slept(awake):
		case silent:
			report(LinkState[S]{State: Unreachable, Problem: "no word from it for " + l.Silence.String()})
		default:
			if l.Now().Sub(started) >= l.MaxBackoff {
				backoff = l.MinBackoff
			}
			wait()
		}
	}
}

func failed[S any](err error) LinkState[S] {
	var incompatible *IncompatibleError
	if errors.As(err, &incompatible) {
		return LinkState[S]{State: Incompatible, Problem: err.Error(), Hello: &incompatible.Theirs}
	}
	return LinkState[S]{State: Unreachable, Problem: err.Error()}
}

func (l *Link[S]) follow(ctx context.Context, c *Client[S], lastSeen time.Time) (silent bool) {
	check := time.NewTicker(l.Check)
	defer check.Stop()
	awake := time.Now()
	for {
		select {
		case <-ctx.Done():
			return false
		case m, ok := <-c.Events():
			if !ok {
				return false
			}
			lastSeen = l.Now()
			l.OnMessage(m)
		case <-check.C:
			if l.Slept(awake) {
				return false
			}
			awake = time.Now()
			if l.Now().Sub(lastSeen) > l.Silence {
				return true
			}
		}
	}
}
