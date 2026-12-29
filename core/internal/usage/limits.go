package usage

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const (
	LimitField        = "usage-limit"
	WindowField       = "budget-window"
	WindowBudgetField = "budget-window-usd"
	WeeklyBudgetField = "budget-weekly-usd"
)

var PlanFields = []settings.Field{{
	Name: LimitField, Type: settings.TypePercent, Default: 90.0, Min: new(0.0), Max: new(100.0), Unit: "%",
	Description: "Scheduled runs on it don't start while the Claude plan's 5-hour or weekly usage is above this share " +
		"(they're recorded as skipped); runs started by hand still run. A run that hits the plan's limit stops " +
		"scheduled runs until it resets.",
}}

var BudgetFields = []settings.Field{
	{
		Name: WindowField, Type: settings.TypeDuration, Default: "5h",
		Description: "Length of its rolling short budget window, at most 7 days.",
	},
	{
		Name: WindowBudgetField, Type: settings.TypeNumber, Default: 2.0, Min: new(0.0), Unit: "USD",
		Description: "What runs may spend on it in the rolling short window (0: no limit); past it, scheduled runs on it don't start.",
	},
	{
		Name: WeeklyBudgetField, Type: settings.TypeNumber, Default: 20.0, Min: new(0.0), Unit: "USD",
		Description: "What runs may spend on it in the rolling 7 days (0: no limit); past it, scheduled runs on it don't start.",
	},
}

type Limits struct {
	Of      string
	Percent float64
	Budgets Budgets
}

func LimitsIn(vals settings.Values, of string) Limits {
	window, _ := vals.Duration(of + WindowField)
	return Limits{Of: of, Percent: vals.Float(of + LimitField),
		Budgets: Budgets{Window: min(window, Week), WindowUSD: vals.Float(of + WindowBudgetField), WeeklyUSD: vals.Float(of + WeeklyBudgetField)}}
}

func (r Report) Fullest() *Window {
	var most *Window
	for i, w := range r.Windows {
		if used, known := w.Share(); known {
			if so, _ := most.Share(); most == nil || used > so {
				most = &r.Windows[i]
			}
		}
	}
	return most
}

func (w *Window) Share() (percent float64, known bool) {
	switch {
	case w == nil:
	case w.UsedPercent != nil:
		return *w.UsedPercent, true
	case w.SpentUSD != nil && w.BudgetUSD != nil && *w.BudgetUSD > 0:
		return 100 * *w.SpentUSD / *w.BudgetUSD, true
	}
	return 0, false
}

func (r Report) FreeAgain() (at time.Time) {
	for _, w := range r.Windows {
		if w.Over && w.ResetsAt != nil && w.ResetsAt.After(at) {
			at = *w.ResetsAt
		}
	}
	return at
}
