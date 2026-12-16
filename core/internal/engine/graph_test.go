//go:build unix

package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAProblemLivesOnTheBrokenThingAndPassesUpThroughWhatIsOn(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	addOnEvents(t, a, "digest", "hook.yaml", recordingHook, "true\n")
	below := func(of func(top *appNode) Node) []problem.Problem {
		t.Helper()
		b := a.reloaded(t)
		top, _, err := b.judgement(b.graph(), &runstatus.Facts{}, true, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(problemsBelow(of(top)), func(p problem.Problem) bool { return p.On != ExternalApp{"cal-app"} })
	}
	top := func(n *appNode) Node { return n }
	hook := func(name string) func(*appNode) Node {
		return func(*appNode) Node { b := a.reloaded(t); x, _ := b.Runnable(name); return b.Assess(x).node }
	}

	if ps := below(top); len(ps) != 1 || ps[0].What.String() != "the app cal-app isn't installed" || ps[0].Severity != problem.Error {
		t.Fatalf("two automations on one missing app: %+v", ps)
	}
	if len(below(hook("brief"))) != 1 || len(below(hook("digest"))) != 1 {
		t.Fatal("an automation doesn't see that what it needs is broken")
	}

	for _, name := range []string{"brief", "digest"} {
		x, _ := a.Runnable(name)
		if err := a.SetEnabled(x, false); err != nil {
			t.Fatal(err)
		}
	}
	if ps := below(top); len(ps) != 0 {
		t.Fatalf("paused automations passed their app's problem up: %+v", ps)
	}
	if len(below(hook("brief"))) != 1 {
		t.Fatal("a paused automation lost sight of its own branch")
	}
}
