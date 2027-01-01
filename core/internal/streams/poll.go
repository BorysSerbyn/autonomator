package streams

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (s Stream) Poll(ctx context.Context, cursor string, log func(format string, args ...any)) Read {
	events, next, err := s.readsWhatsNew(ctx, cursor, log)
	if err != nil {
		return Read{At: time.Now(), Polled: true, Failed: said.TextOf(err)}
	}
	return Read{At: time.Now(), Cursor: &next, Polled: true, Worked: true, Events: events}
}

func (s Stream) readsWhatsNew(ctx context.Context, cursor string, log func(format string, args ...any)) (events []occurrence.Observed, next string, err error) {
	lines, err := s.Open()
	if err != nil {
		return nil, cursor, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	out := &limited{max: MaxPollOutput}
	err = lines(ctx, cursor, out)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, cursor, fmt.Errorf("its poll took longer than %s (its timeout)", s.Timeout)
	}
	if err != nil {
		return nil, cursor, err
	}
	if out.over {
		return nil, cursor, fmt.Errorf("it printed more than %d MiB in one poll", MaxPollOutput>>20)
	}
	now := time.Now()
	next = cursor
	undeclared := s.undeclared(log)
	for i, raw := range bytes.Split(out.buf.Bytes(), []byte("\n")) {
		ev, c, err := ParseLine(raw, now)
		if err != nil {
			return nil, cursor, fmt.Errorf("line %d: %w", i+1, err)
		}
		if c != nil {
			next = *c
		}
		if ev != nil && undeclared.keep(*ev) {
			ev.Stream = s.Name
			events = append(events, *ev)
		}
	}
	return events, next, nil
}

type undeclared struct {
	stream Stream
	log    func(format string, args ...any)
	logged map[string]bool
}

func (s Stream) undeclared(log func(format string, args ...any)) *undeclared {
	return &undeclared{stream: s, log: log, logged: map[string]bool{}}
}

func (u *undeclared) keep(ev occurrence.Observed) bool {
	if u.stream.Events.Prints(ev.Type) {
		return true
	}
	if !u.logged[ev.Type] {
		u.logged[ev.Type] = true
		u.log("stream %s: dropped its %s events: it doesn't declare that type (it declares %s)", u.stream.Name, ev.Type, strings.Join(u.stream.Events.Types(), ", "))
	}
	return false
}
