package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type EvaluatorsFacts struct {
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
	Began time.Time     `json:"began"`
	Took  time.Duration `json:"took"`
	State []string      `json:"state,omitempty"`
	Ran   []RanFacts    `json:"ran,omitempty"`
	Told  []string      `json:"told,omitempty"`
	Quiet bool          `json:"quiet,omitempty"`
}

type RanFacts struct {
	Evaluator string           `json:"evaluator"`
	New       bool             `json:"new,omitempty"`
	Health    runstatus.Health `json:"health,omitempty"`
}
