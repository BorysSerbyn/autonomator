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
	Events            []EventType
}

type EventType struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

const MaxLabel = 80

func (d Definition) Stream(open func() (Lines, error)) Stream {
	return Stream{Name: d.Name(), Mode: d.Mode, Interval: d.Interval, Timeout: d.Timeout, Events: d.Events, Open: open}
}
