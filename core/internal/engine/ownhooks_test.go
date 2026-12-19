package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAReactionThatDoesNothingLeavesNoRun(t *testing.T) {
	for _, c := range []struct {
		acted bool
		err   error
		want  runstatus.Outcome
	}{{false, nil, ""}, {true, nil, runstatus.OutcomeSuccess}, {false, errors.New("down"), runstatus.OutcomeFailed}} {
		var noted []runstatus.Run
		reaction(func(context.Context, *App) (bool, error) { return c.acted, c.err }).Run(context.Background(), nil, dispatch.Due{}, func(r runstatus.Run) { noted = append(noted, r) })
		if c.want == "" && len(noted) > 0 || c.want != "" && (len(noted) != 1 || noted[0].Outcome != c.want) {
			t.Fatalf("acted %v, %v: noted %+v", c.acted, c.err, noted)
		}
	}
}

func TestAStateReactorHearsTheChangesToItsNode(t *testing.T) {
	a := testApp(t)
	changes := []StateChange{&appRead{Name: "cal-app"}, &appClosed{Name: "cal-app"}, &appOpenFailed{Name: "cal-app"}}
	for _, c := range changes {
		named := c.(nodesChange).changed(a.graph)
		if len(named) != 1 || statustree.Key(named[0]) != "app:cal-app" {
			t.Fatalf("%T names %v", c, named)
		}
	}
	h := a.graph.externalApp("cal-app").keeping
	if on := h.Trigger().On; on == nil || on.Stream != changesTo("app:cal-app") {
		t.Fatalf("keeping cal-app open hears %+v", h.Trigger().On)
	}
}
