package streams

import (
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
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
	Dir, Path         string
	Description       string
	Mode              string
	Interval, Timeout time.Duration
	Program           programs.Program
	Events            []EventType
	Source            string
	LineCap           int
}

func (s Stream) lineCap() int {
	if s.LineCap > 0 {
		return s.LineCap
	}
	return MaxLine
}

type EventType struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

const MaxLabel = 80

func (s Stream) Declared() bool { return len(s.Events) > 0 }

func (s Stream) Declares(t string) bool {
	if !s.Declared() {
		return true
	}
	_, ok := s.Label(t)
	return ok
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
