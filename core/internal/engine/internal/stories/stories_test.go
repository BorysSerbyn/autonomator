package stories

import (
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var began = time.Now()

func change(after int, piece string, ran ...passing.Ran) passing.Change {
	return passing.Change{Began: began.Add(time.Duration(after) * time.Millisecond), Of: []string{piece}, Ran: ran}
}

func ran(evaluator string, after int, was, is runstatus.Health) passing.Ran {
	return passing.Ran{Evaluator: evaluator, At: began.Add(time.Duration(after) * time.Millisecond), Moved: true, TurnedRed: was != runstatus.HealthError && is == runstatus.HealthError, Health: string(is)}
}

func TestAStoryNamesWhatTurnedItRedAndNothingElse(t *testing.T) {
	const red, green = runstatus.HealthError, runstatus.HealthOK
	leads := map[string]evaluating.Tree{
		"automation:one": {Top: "automation:one: status", Has: evaluating.Led{"automation:one: runs": true, "automation:one: paused": true, "plugin:cal: reach": true, "automation:one: verdict": true, "automation:one: status": true}},
		"remote:studio":  {Top: "remote:studio: status", Has: evaluating.Led{"remote:studio: what it said": true, "remote:studio: status": true}},
	}
	verdict := func(after int) passing.Ran { return ran("automation:one: verdict", after, "", "") }
	status := func(after int, was, is runstatus.Health) passing.Ran {
		return ran("automation:one: status", after, was, is)
	}
	one := []reporters.TurnedRed{{Key: "automation:one", JudgedAt: "automation:one", WithIt: []string{"core"}}}
	theirs := []reporters.TurnedRed{{Key: "automation:studio:x", JudgedAt: "remote:studio"}}
	together := []passing.Ran{verdict(4), status(5, green, red), ran("core: status", 6, green, red)}
	for what, c := range map[string]struct {
		red          []reporters.TurnedRed
		changes      []passing.Change
		says, leaves []string
	}{
		"one began first and turned it red last, after another had it green": {one,
			[]passing.Change{change(0, "automation:one: runs", verdict(5), status(6, green, red)), change(1, "automation:one: paused", verdict(2), status(3, runstatus.HealthNone, green))},
			[]string{"once automation:one: runs changed", "+6.0 ms           automation:one: status → red"}, []string{"paused", "green"}},
		"it turned red, and was worked out anew": {one,
			[]passing.Change{change(0, "automation:one: runs", verdict(1), status(2, green, red), ran("core: status", 3, green, red), status(5, red, red))},
			[]string{"+2.0 to 3.0 ms    automation:one, core: status → red"}, []string{"still red", "+5.0"}},
		"another only shared a run with it": {one,
			[]passing.Change{change(2, "stream:the clock: ticked", passing.Ran{Evaluator: "automation:one: verdict", At: began}), change(0, "automation:one: runs", together...)},
			[]string{"once automation:one: runs changed"}, []string{"ticked"}},
		"two were worked out together": {one,
			[]passing.Change{change(0, "automation:one: runs", together...), change(1, "plugin:cal: reach", together...)},
			[]string{"automation:one: runs changed", " or plugin:cal: reach changed", "more than one of these"}, nil},
		"two of the same thing were": {one,
			[]passing.Change{change(0, "automation:one: runs", together...), change(1, "automation:one: paused", together...)},
			[]string{"once automation:one: runs, paused changed"}, []string{"more than one of these"}},
		"what was red already": {one,
			[]passing.Change{change(0, "automation:one: runs", verdict(1), status(2, green, red), ran("automation:two: status", 2, red, red), ran("core: status", 3, red, red))},
			[]string{"automation:one: status → red\n    2 more ran"}, []string{"automation:two", "core: status"}},
		"a second problem of what's red": {one,
			[]passing.Change{change(-9, "automation:one: paused", status(-8, green, red), status(2, red, red)), change(0, "automation:one: runs", verdict(1), status(3, red, red))},
			[]string{"once automation:one: paused, runs changed", "automation:one: status → still red"}, nil},
		"what turned it red the time before": {one,
			[]passing.Change{change(-9, "automation:one: paused", status(-8, green, red)), change(0, "automation:one: runs", verdict(1), status(2, red, red))},
			[]string{"once automation:one: runs changed"}, []string{"paused"}},
		"a remote's, while something changed here": {theirs,
			[]passing.Change{change(0, "remote:studio: what it said", ran("remote:studio: status", 1, green, red)), change(0, "automation:one: runs", together...)},
			[]string{"once remote:studio: what it said changed"}, []string{"automation:one"}},
		"a remote's and one here at the same moment": {append(one, theirs...),
			[]passing.Change{change(0, "remote:studio: what it said", ran("remote:studio: status", 1, green, red)), change(1, "automation:one: runs", together...)},
			[]string{"turned red: automation:one, once automation:one: runs changed", "\nturned red: automation:studio:x, once remote:studio: what it said changed"}, []string{" or "}},
		"nothing known to have led to it": {one,
			[]passing.Change{change(0, "plugin:cal: reach", verdict(1))},
			[]string{"turned red: automation:one\n"}, []string{"once", "reach"}},
	} {
		told := strings.Join(Of(c.red, began.Add(-time.Millisecond), c.changes, func(thing string) evaluating.Tree { return leads[thing] }), "\n")
		for _, says := range c.says {
			if !strings.Contains(told, says) {
				t.Errorf("%s: %q isn't there:\n%s", what, says, told)
			}
		}
		for _, leaves := range c.leaves {
			if strings.Contains(told, leaves) {
				t.Errorf("%s: %q has no part in it:\n%s", what, leaves, told)
			}
		}
	}
}
