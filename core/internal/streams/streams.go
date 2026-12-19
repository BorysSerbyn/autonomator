package streams

import (
	"context"
	"io"
	"path/filepath"
	"slices"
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
	Types             []string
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

func (s Stream) Prints(t string) bool { return len(s.Types) == 0 || slices.Contains(s.Types, t) }

func Dir(dataDir string) string { return filepath.Join(dataDir, "streams") }
