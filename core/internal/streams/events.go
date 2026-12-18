package streams

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const (
	CursorEnv = "PA_CURSOR"
	NameEnv   = "PA_STREAM"
)

const (
	MaxIDLength   = 256
	MaxLine       = 1 << 20
	MaxPollOutput = 16 << 20
	MaxCursor     = 4 << 10
)

var typeRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,99}$`)

func ValidType(s string) bool { return typeRE.MatchString(s) }

type line struct {
	ID     *string        `json:"id"`
	Type   string         `json:"type"`
	At     string         `json:"at"`
	Data   map[string]any `json:"data"`
	Cursor *string        `json:"cursor"`
}

type Emitter struct {
	mu      sync.Mutex
	enc     *json.Encoder
	started int64
	n       int
}

func NewEmitter(w io.Writer) *Emitter {
	return &Emitter{enc: json.NewEncoder(w), started: time.Now().UnixNano()}
}

func (e *Emitter) Emit(typ string, data any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.n++
	return e.enc.Encode(emitted{ID: fmt.Sprintf("%d-%d", e.started, e.n), Type: typ, Data: data})
}

type emitted struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

func ParseLine(raw []byte, now time.Time) (ev *occurrence.Observed, cursor *string, err error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil, nil
	}
	var l line
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return nil, nil, fmt.Errorf("not an event or a cursor (a JSON object with id and type, or cursor): %w", err)
	}
	if l.Cursor != nil {
		if l.ID != nil || l.Type != "" || l.At != "" || l.Data != nil {
			return nil, nil, errors.New("a cursor line has only cursor")
		}
		if len(*l.Cursor) > MaxCursor {
			return nil, nil, fmt.Errorf("its cursor is longer than %d bytes", MaxCursor)
		}
		return nil, l.Cursor, nil
	}
	e := occurrence.Observed{Type: l.Type, Data: l.Data, At: now}
	if l.ID != nil {
		e.ID = *l.ID
	}
	if l.At != "" {
		if e.At, err = time.Parse(time.RFC3339, l.At); err != nil {
			return nil, nil, fmt.Errorf("at %q: an RFC 3339 time, like 2026-11-20T09:20:00+01:00", l.At)
		}
	}
	if err := check(e); err != nil {
		return nil, nil, err
	}
	return &e, nil, nil
}

func check(e occurrence.Observed) error {
	switch {
	case e.ID == "":
		return errors.New("an event needs an id")
	case len(e.ID) > MaxIDLength:
		return fmt.Errorf("its id is longer than %d bytes", MaxIDLength)
	case strings.IndexFunc(e.ID, unicode.IsControl) >= 0:
		return errors.New("its id has a control character")
	case !ValidType(e.Type):
		return fmt.Errorf("its type %q: letters, digits and . _ : / - (up to 100), like meeting.started", e.Type)
	}
	return nil
}

func ParseEvent(raw []byte, now time.Time) (occurrence.Observed, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, bytes.TrimSpace(raw)); err != nil {
		return occurrence.Observed{}, fmt.Errorf("the event isn't JSON: %w", err)
	}
	ev, cursor, err := ParseLine(compact.Bytes(), now)
	switch {
	case err != nil:
		return occurrence.Observed{}, err
	case cursor != nil || ev == nil:
		return occurrence.Observed{}, errors.New("give an event: a JSON object with id, type and optionally at and data")
	}
	return *ev, nil
}

func Poll(ctx context.Context, stream Stream, inv programs.Invocation, cursor string) ([]occurrence.Observed, string, error) {
	ctx, cancel := context.WithTimeout(ctx, stream.Timeout)
	defer cancel()
	out := &limited{max: MaxPollOutput}
	inv.Env = append(inv.Env, CursorEnv+"="+cursor, NameEnv+"="+stream.Name)
	inv.Stdout = out
	_, err := programs.Exec(ctx, inv)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, cursor, fmt.Errorf("its poll took longer than %s (its timeout)", stream.Timeout)
	}
	if err != nil {
		return nil, cursor, err
	}
	if out.over {
		return nil, cursor, fmt.Errorf("it printed more than %d MiB in one poll", MaxPollOutput>>20)
	}
	now := time.Now()
	var events []occurrence.Observed
	next := cursor
	undeclared := undeclared{stream: stream, log: inv.Log}
	for i, raw := range bytes.Split(out.buf.Bytes(), []byte("\n")) {
		ev, c, err := ParseLine(raw, now)
		if err != nil {
			return nil, cursor, fmt.Errorf("line %d: %w", i+1, err)
		}
		if c != nil {
			next = *c
		}
		if ev != nil && undeclared.keep(*ev) {
			ev.Stream = stream.Name
			events = append(events, *ev)
		}
	}
	return events, next, nil
}

func Live(ctx context.Context, stream Stream, inv programs.Invocation, cursor string, event func(occurrence.Observed), setCursor func(string), skipped func(error)) error {
	undeclared := undeclared{stream: stream, log: inv.Log}
	lw := &lineWriter{fn: func(raw []byte) {
		ev, c, err := ParseLine(raw, time.Now())
		switch {
		case err != nil:
			skipped(fmt.Errorf("skipped a line it printed: %w", err))
		case c != nil:
			setCursor(*c)
		case ev != nil && undeclared.keep(*ev):
			ev.Stream = stream.Name
			event(*ev)
		}
	}, skipped: skipped, max: stream.lineCap()}
	inv.Env = append(inv.Env, CursorEnv+"="+cursor, NameEnv+"="+stream.Name)
	inv.Stdout = lw
	_, err := programs.Exec(ctx, inv)
	lw.flush()
	if ctx.Err() != nil {
		return nil
	}
	return err
}

type undeclared struct {
	stream Stream
	log    io.Writer
	logged map[string]bool
}

func (u *undeclared) keep(ev occurrence.Observed) bool {
	if u.stream.Declares(ev.Type) {
		return true
	}
	if u.log != nil && !u.logged[ev.Type] {
		if u.logged == nil {
			u.logged = map[string]bool{}
		}
		u.logged[ev.Type] = true
		fmt.Fprintf(u.log, "dropped its %s events: its description file doesn't declare that type (it declares %s)\n",
			ev.Type, strings.Join(u.stream.Types(), ", "))
	}
	return false
}

type limited struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.max - l.buf.Len(); room < len(p) {
		l.over = true
		if room > 0 {
			l.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return l.buf.Write(p)
}

type lineWriter struct {
	mu      sync.Mutex
	max     int
	buf     []byte
	skip    bool
	fn      func([]byte)
	skipped func(error)
}

func (l *lineWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			l.add(p)
			break
		}
		l.add(p[:i])
		if !l.skip {
			l.fn(l.buf)
		}
		l.buf, l.skip = l.buf[:0], false
		p = p[i+1:]
	}
	return n, nil
}

func (l *lineWriter) add(p []byte) {
	if l.skip {
		return
	}
	if len(l.buf)+len(p) > l.max {
		l.skip, l.buf = true, l.buf[:0]
		l.skipped(fmt.Errorf("skipped a line longer than %d KiB", l.max>>10))
		return
	}
	l.buf = append(l.buf, p...)
}

func (l *lineWriter) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buf) > 0 && !l.skip {
		l.fn(l.buf)
	}
	l.buf = nil
}
