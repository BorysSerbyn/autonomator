package streams

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Definition struct {
	programs.Program
	Mode              string
	Interval, Timeout time.Duration
	Events            []EventType
}

type EventType struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

const MaxLabel = 80

func (d Definition) Stream(lines Lines) Stream {
	return Stream{Name: d.Name, Mode: d.Mode, Interval: d.Interval, Timeout: d.Timeout, Types: d.Types(), Lines: lines}
}

func (d Definition) Declared() bool { return len(d.Events) > 0 }

func (d Definition) Declares(t string) bool {
	if !d.Declared() {
		return true
	}
	_, ok := d.Label(t)
	return ok
}

func (d Definition) Label(t string) (string, bool) {
	for _, e := range d.Events {
		if e.Type == t {
			return e.Label, true
		}
	}
	return "", false
}

func (d Definition) Types() []string {
	out := make([]string, len(d.Events))
	for i, e := range d.Events {
		out[i] = e.Type
	}
	return out
}
