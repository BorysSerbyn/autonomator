package engine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

type checksFor struct{ time.Duration }

func (checksFor) Name() string                                     { return "check" }
func (checksFor) Kind() sequencer.Kind                             { return sequencer.Controller }
func (checksFor) Feeds() string                                    { return "" }
func (checksFor) IsAwaited() bool                                  { return true }
func (checksFor) AtMost() time.Duration                            { return 3 * time.Minute }
func (checksFor) Wants(ev sequencer.Event) (sequencer.Event, bool) { return ev, true }
func (checksFor) of() statustree.Node                              { return nil }
func (c checksFor) Fire(context.Context, sequencer.Fired) error {
	time.Sleep(c.Duration)
	return nil
}

type aThingChanges struct{}

func (aThingChanges) apply(w state.Write, g *graph) error {
	g.state.Moved("a thing")
	return nil
}

func TestACommandWaitsAMinuteForWhatItSetsOffAndACheckThatsAskedForUntilItsDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, app, h := newGraph(), &appNode{}, checksFor{90 * time.Second}
		app.exists = existing.Only[statustree.Node](app)
		g.exists = app.exists
		if err := g.sequencer.Subscribe(map[sequencer.Hook][]sequencer.Topic{h: {{From: stateChanges, What: "a thing"}}}); err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		heeded, _ := g.applies(t.Context(), aThingChanges{})
		if err := heeded(t.Context()); err != nil || time.Since(began) != time.Minute {
			t.Errorf("a command waited %s: %v", time.Since(began), err)
		}
		g.sequencer.Going.Wait()
		began = time.Now()
		if err := g.sequencer.Heard(t.Context(), signalOf("a thing"))(t.Context()); err != nil || time.Since(began) != 90*time.Second {
			t.Errorf("whoever asked for the check waited %s: %v", time.Since(began), err)
		}
	})
}
