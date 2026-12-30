package streams

import (
	"context"
	"io"
	"path/filepath"
	"time"
)

const (
	ModePoll = "poll"
	ModeLive = "live"
)

const (
	DefaultInterval = time.Minute
	MinInterval     = 5 * time.Second
	DefaultTimeout  = 30 * time.Second
)

type Stream struct {
	Name              string
	Mode              string
	Interval, Timeout time.Duration
	LineCap           int
	Events            Events
	Open              func() (Lines, error)
}

type Lines func(ctx context.Context, cursor string, w io.Writer) error

type NotStarted struct{ error }

func NeverStarted(why error) error { return NotStarted{why} }

func (n NotStarted) Unwrap() error { return n.error }

func Reading(lines Lines) func() (Lines, error) {
	return func() (Lines, error) { return lines, nil }
}

func (s Stream) lineCap() int {
	if s.LineCap > 0 {
		return s.LineCap
	}
	return MaxLine
}

type Events []EventType

type EventType struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

const MaxLabel = 80

func (es Events) Prints(t string) bool {
	_, ok := es.Label(t)
	return ok || len(es) == 0
}

func (es Events) Label(t string) (string, bool) {
	for _, e := range es {
		if e.Type == t {
			return e.Label, true
		}
	}
	return "", false
}

func (es Events) Types() []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Type
	}
	return out
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "streams") }
