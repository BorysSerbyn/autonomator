package streams

import (
	"bytes"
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
	To     string         `json:"to"`
	Cursor *string        `json:"cursor"`
}

type Emitter struct {
	mu      sync.Mutex
	w       io.Writer
	enc     *json.Encoder
	started int64
	n       int
}

func NewEmitter(w io.Writer) *Emitter {
	return &Emitter{w: w, enc: json.NewEncoder(w), started: time.Now().UnixNano()}
}

func (e *Emitter) Emit(typ string, data any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.enc.Encode(emitted{ID: e.nextID(), Type: typ, Data: data})
}

func (e *Emitter) Hand(typ string, data map[string]any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	in, ok := e.w.(*lineWriter)
	if !ok {
		return errors.New("only the app itself can be handed an event, and something else reads this stream")
	}
	in.hand(occurrence.Observed{ID: e.nextID(), Type: typ, At: time.Now(), Data: data})
	return nil
}

func (e *Emitter) nextID() string {
	e.n++
	return fmt.Sprintf("%d-%d", e.started, e.n)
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
		if l.ID != nil || l.Type != "" || l.At != "" || l.Data != nil || l.To != "" {
			return nil, nil, errors.New("a cursor line has only cursor")
		}
		if len(*l.Cursor) > MaxCursor {
			return nil, nil, fmt.Errorf("its cursor is longer than %d bytes", MaxCursor)
		}
		return nil, l.Cursor, nil
	}
	e := occurrence.Observed{Type: l.Type, Data: l.Data, At: now, To: l.To}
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
	mu       sync.Mutex
	max      int
	buf      []byte
	skip     bool
	fn       func([]byte)
	handed   func(occurrence.Observed)
	skipped  func(error)
	caughtUp func()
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
	l.caughtUp()
	return n, nil
}

func (l *lineWriter) hand(ev occurrence.Observed) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.handed(ev)
	l.caughtUp()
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
		l.caughtUp()
	}
	l.buf = nil
}
