package usage

import (
	"context"
	"fmt"
	"time"
)

type Meter interface {
	Measure(ctx context.Context, in Inputs) (Report, error)
	Kind() string
}

type Inputs struct {
	Now          time.Time
	PlanPath     string
	MaxAge       time.Duration
	LimitPercent float64
	Budgets      Budgets
	Runs         func(since time.Time) ([]Run, error)
	Fetch        func(ctx context.Context) ([]Limit, error)
}

type PlanMeter struct{}

func (PlanMeter) Kind() string { return KindPlan }

func (PlanMeter) Measure(ctx context.Context, in Inputs) (Report, error) {
	plan, err := Refresh(in.PlanPath, in.MaxAge, in.Now, func() ([]Limit, error) { return in.Fetch(ctx) })
	if err != nil {
		return Report{}, err
	}
	return AssessPlan(plan, in.LimitPercent, in.Now), nil
}

type BudgetMeter struct{}

func (BudgetMeter) Kind() string { return KindBudget }

func (BudgetMeter) Measure(_ context.Context, in Inputs) (Report, error) {
	runs, err := in.Runs(in.Now.Add(-max(Week, in.Budgets.Window)))
	if err != nil {
		return Report{}, err
	}
	return AssessBudget(runs, in.Budgets, in.Now), nil
}

type NoMeter struct{}

func (NoMeter) Kind() string { return KindNone }

func (NoMeter) Measure(context.Context, Inputs) (Report, error) {
	return Report{Kind: KindNone, Windows: []Window{}, Title: "No usage limit with this backend: its usage can't be read, and its runs have no cost.", TitleInBody: true}, nil
}

func money(v float64) string { return fmt.Sprintf("$%.2f", v) }
