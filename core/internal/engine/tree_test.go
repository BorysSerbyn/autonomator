//go:build unix

package engine

import (
	"context"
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
	until := time.Now().Add(time.Hour)
	grow := func() Tree {
		t.Helper()
		tree, err := a.reloaded(t).Tree(context.Background(), &runstatus.Status{ValidUntil: &until}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	onTheApp := func(n *problem.Node) []problem.Problem {
		return slices.DeleteFunc(n.All(), func(p problem.Problem) bool { return p.On != ExternalApp{"cal-app"} })
	}

	tree := grow()
	if ps := onTheApp(tree.App); len(ps) != 1 || ps[0].What.String() != "the app cal-app isn't installed" || tree.App.Status() != problem.Error {
		t.Fatalf("two automations on one missing app: %+v", ps)
	}
	if tree.Automations["brief"].Status() != problem.Error || tree.Automations["digest"].Status() != problem.Error {
		t.Fatal("an automation isn't red while what it needs is broken")
	}

	for _, name := range []string{"brief", "digest"} {
		x, _ := a.Runnable(name)
		if err := a.SetEnabled(x, false); err != nil {
			t.Fatal(err)
		}
	}
	tree = grow()
	if ps := onTheApp(tree.App); len(ps) != 0 {
		t.Fatalf("paused automations passed their app's problem up: %+v", ps)
	}
	if len(onTheApp(tree.Automations["brief"])) != 1 {
		t.Fatal("a paused automation lost sight of its own branch")
	}
}
