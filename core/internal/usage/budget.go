package usage

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Budgets struct {
	Window               time.Duration
	WindowUSD, WeeklyUSD float64
}

type Run struct {
	StartedAt time.Time
	CostUSD   float64
}

func AssessBudget(runs []Run, b Budgets, now time.Time) Report {
	r := Report{Kind: KindBudget, Fix: "wait for spend to fall out of the window, or raise the llm.budget.* budgets"}
	for _, w := range []struct {
		name   string
		length time.Duration
		budget float64
	}{{"window", b.Window, b.WindowUSD}, {"week", Week, b.WeeklyUSD}} {
		spent, budget := 0.0, w.budget
		for _, run := range runs {
			if now.Sub(run.StartedAt) < w.length {
				spent += run.CostUSD
			}
		}
		win := Window{Name: w.name, Length: Length(w.length), SpentUSD: &spent, BudgetUSD: &budget, Label: words.Capitalize(w.name) + " (" + Length(w.length) + ")"}
		win.Text, win.Caption = money(spent), "No budget: spend here never stops runs."
		if budget > 0 {
			win.Caption = ""
			win.Text = money(spent) + " of " + money(budget)
		}
		win.Over = budget > 0 && spent > budget
		if win.Over && !r.Over {
			r.Over = true
			r.Reason = fmt.Sprintf("LLM spend in the last %s is $%.2f, past its $%.2f budget (llm.budget.*)",
				win.Length, spent, budget)
		}
		r.Windows = append(r.Windows, win)
	}
	return r
}

func Length(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0:
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	default:
		return d.String()
	}
}
