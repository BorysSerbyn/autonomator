package streams

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Definition struct {
	installation.File
	programs.Program
	Mode              string
	Interval, Timeout time.Duration
	Events            Events
}

func (d Definition) Stream(open func() (Lines, error)) Stream {
	return Stream{Name: d.Name(), Mode: d.Mode, Interval: d.Interval, Timeout: d.Timeout, Events: d.Events, Open: open}
}

var Fields = append([]programs.Field{
	{Name: "mode", Type: "poll or live", Description: "Required. poll: run every interval, printing what's new since its cursor, then exit (a discrete stream: an event shows up to an interval late). live: run once and keep printing events as they happen; started again when it ends."},
	{Name: "events", Type: "map", Description: "The events it prints: each type with its label, what it means in words (key.end: End key pressed). A {EventNoun} listening to it picks its on.type from them, and its windows say the label; an event of another type is dropped. Left out, it may print any type."},
	{Name: "interval", Type: "duration", Description: "poll only: how often it's run (default 1m, at least 5s)."},
	{Name: "timeout", Type: "duration", Description: "poll only: how long one poll may take before it's stopped (default 30s)."},
}, programs.FieldsWithout("writes", "holds", "datasets")...)
