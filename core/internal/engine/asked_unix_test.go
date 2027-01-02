//go:build unix

package engine

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func TestOneYesForAThingAndWhatItNeedsIsNeverShownHalfDone(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	setEnabled(t, a, "backup", true)
	addApp(t, a, "bridge", "true\n", "true\n", true)
	g := a.graph
	writeFile(t, Hooks.file(a.Layout, "backup"), "executable: ./prog\nwrites: false\nneeds: [bridge]\n")
	writeFile(t, Apps.file(a.Layout, "bridge"), "running: ./running\nstart: ./start\nstop: ./stop\n# changed\n")
	told(t, a)
	n, e := g.automation("backup"), g.externalApp("bridge")
	approvals := map[string]trust.Approval{n.Key(): reviewOf(n).Approval, e.Key(): reviewOf(e).Approval}
	if reviewOf(n).Trusted || reviewOf(e).Trusted {
		t.Fatal("they're trusted already, so this tests nothing")
	}
	halves := 0
	g.eachStatus(func(*wholeStatus) {
		if reviewOf(n).Trusted != reviewOf(e).Trusted {
			halves++
		}
	})
	slowed(t, a, 30*time.Millisecond, "change app bridge as it's asked to")
	if err := ownOf(a).TrustAs(approvals); err != nil || !reviewOf(n).Trusted || !reviewOf(e).Trusted || halves > 0 {
		t.Fatalf("shown half done %d times: %v", halves, err)
	}
}

func TestACommandSaysWhyItsChangeCouldntBeMade(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	n := a.graph.automation("backup")
	changesAnother := askedOfIt{n, func(w looper.Write, n *automation) error { n.g.notifyTool().IsNeededNow(w); return nil }}
	if err := a.change(changesAnother); !errors.As(err, new(looper.NotItsOwn)) {
		t.Fatalf("one that changes another thing: %v", err)
	}
	if _, err := asked(a).Delete(Hooks, "backup"); err != nil {
		t.Fatal(err)
	}
	if err := a.change(askedOfIt{n, func(looper.Write, *automation) error { return nil }}); err == nil || !strings.Contains(err.Error(), "automation backup isn't there any more") {
		t.Fatalf("one of what has gone: %v", err)
	}
}

type askedOfIt changeOf[*automation]

func (c askedOfIt) asks(*graph) ([]*askedChange, error) { return asksOf(c.of, nil, c.change) }
