package engine

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

const schedulerGrace = 2 * time.Minute

const stuckGrace = 5 * time.Minute

const maxRunDuration = 25 * time.Minute

func stuck(run runstatus.Run, now time.Time) bool {
	if run.Outcome != runstatus.OutcomeRunning {
		return false
	}
	if run.Deadline != nil {
		return now.Sub(*run.Deadline) > stuckGrace
	}
	return now.Sub(run.StartedAt) > maxRunDuration
}

func runningNow(run *runstatus.Run, now time.Time) bool {
	return run != nil && run.Outcome == runstatus.OutcomeRunning && !stuck(*run, now)
}

func busy(r runstatus.Ran) bool {
	return r.LastRun != nil && (r.LastRun.Outcome == runstatus.OutcomeRunning || r.LastRun.Outcome == runstatus.OutcomeQueued)
}

func runTrouble(name string, last *runstatus.Run, now time.Time) (what said.Text, run string) {
	switch {
	case last == nil:
	case stuck(*last, now):
		return said.T(name + " is stuck: its run is still going past its deadline"), ""
	case last.Outcome != runstatus.OutcomeRunning && last.Outcome.Health() == runstatus.HealthError:
		return said.T(name + " " + outcomeText(last.Outcome)), last.ID
	}
	return said.Text{}, ""
}

func outcomeText(o runstatus.Outcome) string {
	switch o {
	case runstatus.OutcomeNeedsReauth:
		return "needs a sign-in"
	case runstatus.OutcomeMissed:
		return "missed its run"
	case runstatus.OutcomeSkipped:
		return "was skipped"
	case runstatus.OutcomeFailed:
		return "failed"
	case runstatus.OutcomeRunning:
		return "is running"
	case runstatus.OutcomeQueued:
		return "is waiting for its turn"
	case runstatus.OutcomeStopped:
		return "was stopped"
	}
	return "succeeded"
}

func calm(e runstatus.Entry, now time.Time) said.Text {
	if run := e.LastRun; run != nil {
		switch run.Outcome {
		case runstatus.OutcomeRunning:
			return said.T("Running since " + run.StartedAt.Local().Format("15:04"))
		case runstatus.OutcomeQueued:
			if !run.ReasonSays.IsZero() {
				return capitalized(run.ReasonSays)
			}
			if run.Reason != "" {
				return capitalized(said.T(run.Reason))
			}
			return said.T("Waiting for its turn")
		}
	}
	summary := "Runs by hand"
	switch {
	case e.Stream != "":
		summary = "Waiting for events"
	case e.NextRunAt != nil:
		summary = "Next: " + words.Soon(*e.NextRunAt, now)
	}
	return said.T(summary)
}

func capitalized(t said.Text) said.Text {
	if len(t.Parts) > 0 && t.Parts[0].Text != "" {
		t.Parts = append([]said.Part{{Text: words.Capitalize(t.Parts[0].Text)}}, t.Parts[1:]...)
	}
	return t
}

func gapsText(n int, oldest time.Time) string {
	at := oldest.Local().Format("Mon 2 Jan 15:04")
	if n == 1 {
		return "1 run to catch up, " + at
	}
	return fmt.Sprintf("%s runs to catch up, the oldest %s", runstatus.GapCount(n), at)
}

var stoppedFirst = forgetter{able: func(g *graph, d deletion) error {
	if n, ok := g.installedOwner(d.name).(interface{ going() string }); ok {
		if what := n.going(); what != "" {
			return said.Errorf("%s: stop it first (`%s`), then delete it", what, said.Cmd("stop", d.name))
		}
	}
	return nil
}, forget: func(*graph, deletion) error { return nil }}

func (n *automation) going() string {
	_, open := n.hook.runs.Newest(func(e history.Entry) bool { return e.FinishedAt == nil })
	switch {
	case n.gaps.CatchingUp() != nil:
		return n.name + " is catching up"
	case open:
		return n.name + " has a run going"
	}
	return ""
}
