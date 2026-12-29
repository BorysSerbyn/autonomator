package views

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func TestAProvidersUsageInALine(t *testing.T) {
	percent := func(p float64) *float64 { return &p }
	for want, r := range map[string]usage.Report{
		"61% of the week":               {Kind: usage.KindPlan, LimitPercent: 90, Windows: []usage.Window{{Length: "5h", UsedPercent: percent(12)}, {Length: "7d", UsedPercent: percent(61)}}},
		"70% of the 5h limit":           {Kind: usage.KindPlan, LimitPercent: 90, Windows: []usage.Window{{Length: "5h", UsedPercent: percent(70)}, {Length: "7d", UsedPercent: percent(61)}}},
		"$0.84 of $2.00 in the last 5h": {Kind: usage.KindBudget, Windows: []usage.Window{{Length: "5h", SpentUSD: percent(0.84), BudgetUSD: percent(2)}, {Length: "7d", SpentUSD: percent(1), BudgetUSD: percent(20)}}},
		"$1.00 in the last 7d":          {Kind: usage.KindBudget, Windows: []usage.Window{{Length: "5h", SpentUSD: percent(0.84)}, {Length: "7d", SpentUSD: percent(1)}}},
		"No limit here":                 {Kind: usage.KindNone},
	} {
		is := Provider(engine.Provider{Name: "p", NoLimit: "No limit here", Usage: &r}, time.Now()).Usage
		if is.Text != want {
			t.Errorf("%+v is said as %q, want %q", r, is.Text, want)
		}
		if is.Percent != nil && (*is.Percent < 0 || *is.Percent > 100) {
			t.Errorf("%s fills its bar to %v", want, *is.Percent)
		}
	}
}
