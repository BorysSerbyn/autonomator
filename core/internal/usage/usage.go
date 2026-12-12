package usage

import "time"

const (
	KindPlan   = "plan"
	KindBudget = "budget"
	KindNone   = "none"
)

const Week = 7 * 24 * time.Hour

type Report struct {
	Kind         string       `json:"kind" jsonschema:"enum=plan,enum=budget,enum=none" desc:"Kind is \"plan\" (claude-code: the Claude plan's usage against\nllm.usage-limit), \"budget\" (api on Anthropic's API: spend against llm.budget.*) or \"none\"\n(a backend with no usage limit in the app, e.g. codex: no windows, never over)."`
	LimitPercent float64      `json:"limitPercent,omitempty" desc:"LimitPercent is llm.usage-limit (plan)."`
	Windows      []Window     `json:"windows"`
	FetchedAt    *time.Time   `json:"fetchedAt,omitempty" desc:"FetchedAt is when the plan's usage was last read from Claude Code\n(plan); ReadError why the last try failed, when it did (the last\nreading still stands; with none, runs go ahead)."`
	ReadError    string       `json:"readError,omitempty"`
	RecordedAt   *time.Time   `json:"recordedAt,omitempty" desc:"RecordedAt is when Claude Code's status line last recorded the plan's\nusage (plan; the fallback while /usage can't be read)."`
	Models       []ModelUsage `json:"models,omitempty" desc:"Models are single models' weekly limits (plan; shown, not applied)."`
	Over         bool         `json:"over" desc:"Over is true when either window is past its limit; Reason says which."`
	Reason       string       `json:"reason,omitempty"`
	Fix          string       `json:"-"`
}

type ModelUsage struct {
	Model       string    `json:"model"`
	UsedPercent float64   `json:"usedPercent"`
	ResetsAt    time.Time `json:"resetsAt"`
}

type Window struct {
	Name        string     `json:"name" desc:"Name is \"session\" or \"weekly\" (plan), \"window\" or \"week\" (budget)."`
	Length      string     `json:"length" desc:"Length is the window's length (\"5h\", \"7d\")."`
	UsedPercent *float64   `json:"usedPercent,omitempty" desc:"UsedPercent is how much of the plan's limit is used, and ResetsAt when\nit resets (plan; absent: not known)."`
	ResetsAt    *time.Time `json:"resetsAt,omitempty"`
	SpentUSD    *float64   `json:"spentUsd,omitempty" desc:"SpentUSD is what runs spent in it, and BudgetUSD its budget (budget;\na budget of 0 is none)."`
	BudgetUSD   *float64   `json:"budgetUsd,omitempty"`
	Over        bool       `json:"over"`
}
