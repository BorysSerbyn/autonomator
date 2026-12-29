package stories

import (
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestOfChangesAtTheSameTimeOnlyThoseThatMayHaveDoneItAreBlamed(t *testing.T) {
	now := time.Now()
	of := func(after time.Duration, piece string, ran ...passing.Ran) *passing.Change {
		return &passing.Change{Began: now.Add(after), Of: []string{piece}, Ran: ran}
	}
	verdict := passing.Ran{Evaluator: "automation:one: verdict", At: now, Moved: true}
	status := passing.Ran{Evaluator: "automation:one: status", At: now, Moved: true, Health: runstatus.HealthError}
	app := passing.Ran{Evaluator: "core: status", At: now, Moved: true, Health: runstatus.HealthError}
	failed := of(0, "automation:one: runs", verdict, status, app)
	over := of(time.Millisecond, "automation:one: inFlight", verdict, status, app)
	broke := of(time.Millisecond, "plugin:cal: reach", verdict, status, app)
	ticked := of(2*time.Millisecond, "stream:the clock: ticked", passing.Ran{Evaluator: verdict.Evaluator, At: now}, app)
	ledTo := evaluating.Led{"automation:one: runs": true, "automation:one: inFlight": true, "plugin:cal: reach": true, "stream:the clock: ticked": true, verdict.Evaluator: true, status.Evaluator: true}
	red := reporters.TurnedRed{Itself: []string{"automation:one"}}
	for what, c := range map[string]struct {
		changes []*passing.Change
		blamed  []string
	}{
		"one that did it, and one that shared a run": {[]*passing.Change{ticked, failed}, []string{"runs"}},
		"two worked out together":                    {[]*passing.Change{broke, failed}, []string{"runs", "reach"}},
		"two of the same thing":                      {[]*passing.Change{over, failed}, []string{"runs, inFlight"}},
	} {
		said := Of(red, c.changes, ledTo)
		first, _, _ := strings.Cut(said, "\n")
		for _, piece := range []string{"runs", "inFlight", "reach", "ticked"} {
			if blamed := strings.Contains(first, piece); blamed != strings.Contains(strings.Join(c.blamed, " "), piece) {
				t.Errorf("%s: %s is blamed: %t\n%s", what, piece, blamed, said)
			}
		}
		if together := strings.Contains(first, "more than one of these"); together != (len(c.blamed) > 1) {
			t.Errorf("%s: %s", what, first)
		}
	}
}
