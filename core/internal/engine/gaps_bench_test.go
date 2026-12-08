package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// An every-minute routine whose runs stand alone, on for its 14-day window
// with a run (a tenth failed, each with a result) at every occurrence: what
// working out its gaps costs (go test -bench Gaps -benchmem -run ^$).
func BenchmarkGapsEveryMinute(b *testing.B) {
	a := testApp(b)
	x := writeGapsRoutine(b, a, "often", "automator.schedule: \"* * * * *\"\nautomator.each-run: stands-alone\n")
	now := time.Now().Truncate(time.Minute)
	from := now.Add(-14 * 24 * time.Hour)
	turnOn(b, a, "often", "* * * * *", from)
	dir := filepath.Join(a.Layout.History(), "often")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		b.Fatal(err)
	}
	text := strings.Repeat("did the thing. ", 70)
	runs := 0
	for t := from.Add(time.Minute); t.Before(now); t = t.Add(time.Minute) {
		e := history.Entry{ID: history.RunID("often", t), Routine: "often", Trigger: "schedule", For: &t, Occurrence: occurrence.Key(t),
			StartedAt: t, Outcome: runstatus.OutcomeSuccess, Result: &agent.Result{Text: text, Writes: []agent.Write{}}}
		if runs%10 == 0 {
			e.Outcome, e.Reason = runstatus.OutcomeFailed, "it failed"
		}
		data, _ := json.Marshal(e)
		if err := os.WriteFile(filepath.Join(dir, strings.TrimPrefix(e.ID, "often/")+".json"), data, 0o600); err != nil {
			b.Fatal(err)
		}
		runs++
	}
	b.ResetTimer()
	for b.Loop() {
		gaps, err := a.Gaps(x, now)
		if err != nil || len(gaps) != runstatus.MaxGaps {
			b.Fatal(len(gaps), err)
		}
	}
	b.ReportMetric(float64(runs), "runs")
}
