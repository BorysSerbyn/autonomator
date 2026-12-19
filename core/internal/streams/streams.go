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
	Events            []EventType
	Open              func() (Lines, error)
}

type Lines func(ctx context.Context, cursor string, w io.Writer) error

func Reading(lines Lines) func() (Lines, error) {
	return func() (Lines, error) { return lines, nil }
}

func (s Stream) lineCap() int {
	if s.LineCap > 0 {
		return s.LineCap
	}
	return MaxLine
}

func (s Stream) Prints(t string) bool {
	_, ok := s.Label(t)
	return ok || len(s.Events) == 0
}

func (s Stream) Label(t string) (string, bool) {
	for _, e := range s.Events {
		if e.Type == t {
			return e.Label, true
		}
	}
	return "", false
}

func (s Stream) Types() []string {
	out := make([]string, len(s.Events))
	for i, e := range s.Events {
		out[i] = e.Type
	}
	return out
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "streams") }
