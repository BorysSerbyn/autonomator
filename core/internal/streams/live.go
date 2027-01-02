package streams

import (
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (s Stream) Live(ctx context.Context, lines Lines, cursor string, read func(Read), log func(format string, args ...any)) error {
	declares := s.declares(log)
	var unread Read
	readIt := func() {
		if len(unread.Events) > 0 || unread.Cursor != nil {
			unread.At = time.Now()
			read(unread)
			unread = Read{}
		}
	}
	skipped := func(err error) {
		readIt()
		if ctx.Err() == nil {
			read(Read{At: time.Now(), Failed: said.TextOf(err)})
		}
	}
	lw := &lineWriter{fn: func(raw []byte) {
		ev, c, err := ParseLine(raw, time.Now())
		switch {
		case err != nil:
			skipped(fmt.Errorf("skipped a line it printed: %w", err))
		case c != nil:
			unread.Cursor = c
			readIt()
		case ev != nil && declares(*ev):
			ev.Stream = s.Name
			unread.Events = append(unread.Events, *ev)
		}
	}, skipped: skipped, caughtUp: readIt, max: MaxLine}
	err := lines(ctx, cursor, lw)
	lw.flush()
	if ctx.Err() != nil {
		return nil
	}
	return err
}
