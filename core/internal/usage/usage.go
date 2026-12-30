package usage

import "time"

const (
	KindPlan   = "plan"
	KindBudget = "budget"
	KindNone   = "none"
)

const Week = 7 * 24 * time.Hour

type Report struct {
	Provider     string       `json:"provider,omitempty"`
	Kind         string       `json:"kind"`
	LimitPercent float64      `json:"limitPercent,omitempty"`
	Windows      []Window     `json:"windows"`
	FetchedAt    *time.Time   `json:"fetchedAt,omitempty"`
	ReadError    string       `json:"readError,omitempty"`
	RecordedAt   *time.Time   `json:"recordedAt,omitempty"`
	Models       []ModelUsage `json:"models,omitempty"`
	Over         bool         `json:"over"`
	Reason       string       `json:"reason,omitempty"`
	Raise        string       `json:"-"`
	CantRead     bool         `json:"-"`
}

type ModelUsage struct {
	Model       string    `json:"model"`
	UsedPercent float64   `json:"usedPercent"`
	ResetsAt    time.Time `json:"resetsAt"`
}

type Window struct {
	Name        string     `json:"name"`
	Length      string     `json:"length"`
	UsedPercent *float64   `json:"usedPercent,omitempty"`
	ResetsAt    *time.Time `json:"resetsAt,omitempty"`
	SpentUSD    *float64   `json:"spentUsd,omitempty"`
	BudgetUSD   *float64   `json:"budgetUsd,omitempty"`
	Over        bool       `json:"over"`
}
