package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	HowItsSet       = "how it's set"
	WhatItsFileSays = "what its file says"
	HowItsRunsGo    = "how its runs go"
	WhatElseItKnows = "what else it knows"
	HowItsHooksGo   = "how its hooks go"
	TheVerdict      = "verdict"
	TheStatus       = "status"

	LogsTheStatus       = "log status changes"
	NotifiesOfTheStatus = "notify of status changes"
)

type EvaluatorsFacts struct {
	Shows     string           `json:"shows"`
	LastTick  string           `json:"lastTick"`
	Each      []EvaluatorFacts `json:"each"`
	Reporters []ListenerFacts  `json:"reporters"`
	Changes   []ChangeFacts    `json:"changes"`
}

type ListenerFacts struct {
	Name    string   `json:"name"`
	State   []string `json:"state,omitempty"`
	Outputs []string `json:"outputs,omitempty"`
}

type EvaluatorFacts struct {
	ListenerFacts
	Of     string           `json:"of"`
	Step   int              `json:"step"`
	Health runstatus.Health `json:"health,omitempty"`
}

type ChangeFacts struct {
	Began time.Time  `json:"began"`
	Quiet bool       `json:"quiet,omitempty"`
	State []string   `json:"state,omitempty"`
	Ran   []RanFacts `json:"ran,omitempty"`
	Told  []string   `json:"told,omitempty"`
}

type RanFacts struct {
	Evaluator string           `json:"evaluator"`
	After     time.Duration    `json:"after"`
	New       bool             `json:"new,omitempty"`
	Health    runstatus.Health `json:"health,omitempty"`
}
