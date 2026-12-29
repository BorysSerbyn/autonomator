package engine

import (
	"encoding/json"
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
	WhatItSays      = "what it says of itself"
	ItsRow          = "its row"
	WhatDayItIs     = "what day it is"
	WithTheRemotes  = "status with the remotes"
	ShowsTheWatch   = "what the watch shows"

	LogsTheStatus       = "log status changes"
	NotifiesOfTheStatus = "notify of status changes"
)

const (
	EndStatus        = "status"
	EndSetup         = "setup"
	EndAutomations   = "automations"
	EndStreams       = "streams"
	EndNotifications = "notifications"
	EndRemotes       = "remotes"
	EndUpdates       = "updates"
	EndUsage         = "usage"
)

type EvaluatorsFacts struct {
	Ends      []EndFacts       `json:"ends"`
	LastTick  string           `json:"lastTick"`
	Each      []EvaluatorFacts `json:"each"`
	Reporters []ListenerFacts  `json:"reporters"`
	Changes   []ChangeFacts    `json:"changes"`
}

type EndFacts struct {
	Word    string          `json:"word"`
	Shows   string          `json:"shows"`
	Reached string          `json:"reached"`
	Shown   json.RawMessage `json:"shown,omitempty"`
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
	Began   time.Time  `json:"began"`
	Because *time.Time `json:"because,omitempty"`
	State   []string   `json:"state,omitempty"`
	Ran     []RanFacts `json:"ran,omitempty"`
	Told    []string   `json:"told,omitempty"`
}

type RanFacts struct {
	Evaluator string           `json:"evaluator"`
	After     time.Duration    `json:"after"`
	New       bool             `json:"new,omitempty"`
	Health    runstatus.Health `json:"health,omitempty"`
}
