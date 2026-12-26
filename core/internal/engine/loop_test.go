package engine

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type probe struct {
	leafOfTheApp
	elements
	seen atomic.Pointer[string]
}

func (*probe) Key() string                 { return "probe" }
func (*probe) Name() string                { return "probe" }
func (*probe) Verdict() statustree.Verdict { return statustree.Verdict{} }

func (*probe) tend(*graph) {}

func sees(n *probe, what string) *owned[*probe] {
	return &owned[*probe]{n, func(n *probe) (bool, error) { return holds(&n.seen, what), nil }}
}

var anyChange = wake{Trigger: Trigger{Stream: stateChanges}, reads: In{State: true}}

func probed(g *graph) *probe { return needed(g.app, &probe{}) }

func TestWhatASubmitChangedIsThereOnceItReturns(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	for _, seen := range []string{"one", "two", "three"} {
		if err := g.loop.submit(&sensing, Changes{Mutations: []Mutation{sees(n, seen)}}); err != nil {
			t.Fatal(err)
		}
		if got := n.seen.Load(); got == nil || *got != seen {
			t.Fatalf("read %v after submitting %s", got, seen)
		}
	}
}

func TestAHookThatBreaksItsKindsFlowFailsAndChangesNothing(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	told := func(context.Context, dispatch.Due, func(Changes) error) error { return nil }
	for _, c := range []struct {
		hook    *Hook
		changes Changes
	}{
		{newHook("tells and writes", theStatus, reporting, told), Changes{Mutations: []Mutation{sees(n, "x")}}},
		{newHook("senses and tells", anyChange, sensing, told), Changes{Notifications: []Notification{{Notification: notifications.Notification{Title: "hi"}}}}},
		{newHook("acts and writes", anyChange, actuating, told), Changes{Mutations: []Mutation{sees(n, "x")}}},
	} {
		h := c.hook
		h.act = func(_ context.Context, _ dispatch.Due, submit func(Changes) error) error {
			return submit(c.changes)
		}
		err := g.runOwn(context.Background(), h, dispatch.Due{})
		if !errors.Is(err, errBrokeItsFlow) || n.seen.Load() != nil || len(g.notifyTool().notices().Kept()) > 0 {
			t.Errorf("%s: %v", h.Name, err)
		}
		if run := h.LastRun(); run == nil || run.Outcome != runstatus.OutcomeFailed {
			t.Errorf("%s: its run %+v", h.Name, run)
		}
	}
}

func TestAnOwnHooksRunIsRecordedOnlyWhenItChangedSomethingOrFailed(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	var found ownChange[*probe]
	var failure error
	h := g.sensor(n, does("try"), onStream("s"), func(context.Context, *App, dispatch.Due) (ownChange[*probe], error) {
		return found, failure
	})
	ran := func(want string) {
		t.Helper()
		before := h.LastRun()
		_ = g.runOwn(context.Background(), h, dispatch.Due{})
		after := h.LastRun()
		switch {
		case want == "" && !reflect.DeepEqual(after, before):
			t.Fatalf("recorded %+v", after)
		case want != "" && (reflect.DeepEqual(after, before) || after.Outcome != runstatus.Outcome(want)):
			t.Fatalf("recorded %+v, want %s", after, want)
		}
	}
	ran("")
	failure = errors.New("couldn't")
	ran(string(runstatus.OutcomeFailed))
	failure = nil
	ran(string(runstatus.OutcomeSuccess))
	ran("")
	found = sees(n, "seen").change
	ran(string(runstatus.OutcomeSuccess))
}

func TestANodeDroppedIsNoLongerToldRed(t *testing.T) {
	g := loaded(testApp(t))
	probed(g)
	n := Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: "probe failed"}, About: "probe", Red: true}}
	if err := g.loop.submit(&reporting, Changes{Notifications: []Notification{n}}); err != nil {
		t.Fatal(err)
	}
	if told := toldRed(g); !slices.Equal(told, []string{"probe"}) {
		t.Fatalf("told red: %q", told)
	}
	g.theApp().parts = g.parts
	if err := errors.Join(g.settle(t.Context()), ranNamed(g.app, "forget what was last told of what's gone")); err != nil {
		t.Fatal(err)
	}
	if told := toldRed(g); len(told) != 0 {
		t.Fatalf("told red after it was dropped: %q", told)
	}
}

func TestAReadingThatChangesNothingWakesNothing(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	var woken [][]string
	g.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		woken = append(woken, changed)
		return nil
	}, nil)
	for range 2 {
		if err := g.loop.submit(&sensing, Changes{Mutations: []Mutation{sees(n, "same")}}); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(woken, [][]string{{"probe"}}) {
		t.Fatalf("woken: %q", woken)
	}
}

func TestTakingFilesInNamesWhatItAddsDropsAndChanges(t *testing.T) {
	a := testApp(t)
	g := loaded(a)
	var woken [][]string
	g.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		woken = append(woken, changed)
		return nil
	}, nil)
	held := func() []string {
		t.Helper()
		woken = nil
		if err := g.settle(context.Background()); err != nil {
			t.Fatal(err)
		}
		return slices.Concat(woken...)
	}
	if got := held(); len(got) != 0 {
		t.Fatalf("taking in what was there already named %q", got)
	}
	src := "Go.\n"
	writeFile(t, promptPath(a.Layout, "p", src), src)
	added := held()
	p := "automation:p"
	if !slices.Contains(added, p) {
		t.Fatalf("adding p named %q", added)
	}
	if err := os.Remove(promptPath(a.Layout, "p", src)); err != nil {
		t.Fatal(err)
	}
	if got := held(); !slices.Contains(got, p) {
		t.Fatalf("dropping p named %q", got)
	}
}

func remembering(red ...string) (m reporters.Memory) {
	for _, key := range red {
		m.Notices = append(m.Notices, reporters.Notice{About: key, Red: true})
	}
	return m
}

func toldRed(g *graph) []string { return g.notifyTool().toldRed() }
