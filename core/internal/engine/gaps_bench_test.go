package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func BenchmarkGapsEveryMinute(b *testing.B) {
	a := testApp(b)
	x := writeGapsRoutine(b, a, "often", "autonomator.schedule: \"* * * * *\"\nautonomator.each-run: stands-alone\n")
	now := time.Now().Truncate(time.Minute)
	from := now.Add(-14 * 24 * time.Hour)
	on := occurrence.Listening{Schedule: "* * * * *", Since: from}
	turnOn(b, a, "often", string(on.Schedule), on.Since)
	dir := filepath.Join(a.Layout.History(), "often")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		b.Fatal(err)
	}
	text := strings.Repeat("did the thing. ", 70)
	runs := 0
	for o := range on.Replay("x", now.Add(-time.Nanosecond)) {
		t := o.At()
		e := history.Entry{ID: history.RunID("often", t), Routine: "often", Trigger: "schedule", For: &t, Occurrence: occurrence.Key(t),
			StartedAt: t, Outcome: runstatus.OutcomeSuccess, Result: &llm.Result{Text: text, Writes: []llm.Write{}}}
		if runs%10 == 0 {
			e.Outcome, e.Reason = runstatus.OutcomeFailed, "it failed"
		}
		data, _ := json.Marshal(e)
		if err := os.WriteFile(filepath.Join(dir, strings.TrimPrefix(e.ID, "often/")+".json"), data, 0o600); err != nil {
			b.Fatal(err)
		}
		runs++
	}
	start := time.Now()
	if _, err := a.Gaps(x, now); err != nil {
		b.Fatal(err)
	}
	cold := time.Since(start)
	b.ResetTimer()
	for b.Loop() {
		gaps, err := a.Gaps(x, now)
		if err != nil || len(gaps) != runstatus.MaxGaps {
			b.Fatal(len(gaps), err)
		}
	}
	b.ReportMetric(float64(runs), "runs")
	b.ReportMetric(float64(cold.Milliseconds()), "cold-ms")
}
