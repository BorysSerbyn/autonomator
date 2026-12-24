package engine

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func TestNoClientSubmitsWhatOnlyTheDaemonRecords(t *testing.T) {
	for _, kind := range []string{"ranRun", "ranEnded", "wokeUp", "gapsCameDue", "catchUpEnded", "appRead"} {
		if _, err := requestOf(map[string]any{"kind": kind, "fields": map[string]any{}}); err == nil {
			t.Errorf("the socket takes %s", kind)
		}
	}
	if _, err := requestOf(map[string]any{"kind": "settingChanged", "fields": map[string]any{"Key": "x"}}); err != nil {
		t.Fatalf("a command's change: %v", err)
	}
}

func TestAHookIsWokenOnlyByWhatItsKindReads(t *testing.T) {
	g, n, nothing := newGraph(), &probe{}, func(context.Context, *App, dispatch.Due) ([]Mutation, error) { return nil, nil }
	g.sensor(n, does("reads the outside"), onStream("mail"), nothing)
	g.sensor(n, does("reads the state"), changeTo(&appNode{}), nothing)
	g.controller(n, does("on the clock"), every(time.Hour), nothing)
	g.controller(n, does("on my files"), myFiles, nothing)
	g.actuator(n, does("on the clock"), every(time.Hour), said.Text{}, pace{}, func(*App) task { return task{} })
	for name, build := range map[string]func(){
		"a controller on an outside stream": func() { g.controller(n, does("x"), onStream("mail"), nothing) },
		"an actuator on an outside stream":  func() { g.actuator(n, does("x"), onStream("mail"), said.Text{}, pace{}, nil) },
		"a sensor on the status":            func() { g.sensor(n, does("x"), theStatus, nothing) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s was built", name)
				}
			}()
			build()
		}()
	}
}
