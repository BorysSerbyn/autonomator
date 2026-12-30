package usage

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type Meter interface {
	Measure(ctx context.Context, in Inputs) (Measured, error)
	Kind() string
	Fields() []settings.Field
}

type Measured struct {
	Report
	Plan Plan
}

type Inputs struct {
	Now        time.Time
	Plan       Plan
	StatusLine Windows
	LimitsHit  Windows
	MaxAge     time.Duration
	Limits     Limits
	Runs       func(since time.Time) ([]Run, error)
	Fetch      func(ctx context.Context) ([]Limit, error)
}

type PlanMeter struct{}

func (PlanMeter) Kind() string { return KindPlan }

func (PlanMeter) Fields() []settings.Field { return PlanFields }

func (PlanMeter) Measure(ctx context.Context, in Inputs) (Measured, error) {
	plan := in.Plan.refreshed(in.MaxAge, in.Now, func() ([]Limit, error) { return in.Fetch(ctx) })
	return Measured{AssessPlan(plan, in.StatusLine, in.LimitsHit, in.Limits, in.Now), plan}, nil
}

type BudgetMeter struct{}

func (BudgetMeter) Kind() string { return KindBudget }

func (BudgetMeter) Fields() []settings.Field { return BudgetFields }

func (BudgetMeter) Measure(_ context.Context, in Inputs) (Measured, error) {
	runs, err := in.Runs(in.Now.Add(-Week))
	if err != nil {
		return Measured{}, err
	}
	return Measured{Report: AssessBudget(runs, in.Limits, in.Now)}, nil
}

type NoMeter struct{}

func (NoMeter) Kind() string { return KindNone }

func (NoMeter) Fields() []settings.Field { return nil }

func (NoMeter) Measure(context.Context, Inputs) (Measured, error) {
	return Measured{Report: Report{Kind: KindNone, Windows: []Window{}}}, nil
}
