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
	declares := s.declares(log)
	for i, raw := range bytes.Split(out.buf.Bytes(), []byte("\n")) {
		ev, c, err := ParseLine(raw, now)
		if err != nil {
			return nil, cursor, fmt.Errorf("line %d: %w", i+1, err)
		}
		if c != nil {
			next = *c
		}
		if ev != nil && declares(*ev) {
			ev.Stream = s.Name
			events = append(events, *ev)
		}
	}
	return events, next, nil
}

func (s Stream) declares(log func(format string, args ...any)) func(ev occurrence.Observed) bool {
	logged := map[string]bool{}
	return func(ev occurrence.Observed) bool {
		does := s.Events.Prints(ev.Type)
		if !does && !logged[ev.Type] {
			logged[ev.Type] = true
			log("stream %s: dropped its %s events: it doesn't declare that type (it declares %s)", s.Name, ev.Type, strings.Join(s.Events.Types(), ", "))
		}
		return does
	}
}
