package engine

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type probe struct {
	leafOfTheApp
	tending
	seen atomic.Pointer[string]
}

func (*probe) Key() string                 { return "probe" }
func (*probe) Name() string                { return "probe" }
func (*probe) Verdict() statustree.Verdict { return statustree.Verdict{} }

func (*probe) tend(*graph) {}

func sees(n *probe, what string) *changeOf[*probe] {
	return &changeOf[*probe]{n, func(n *probe) (bool, error) { return holds(&n.seen, what), nil }, deed{}}
}

var anyChange = fromStateChange{Stream: stateChanges}

func probed(g *graph) *probe { return needed(g.app, &probe{}) }

func TestWhatTheLoopChangedIsThereOnceItReturns(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	for _, seen := range []string{"one", "two", "three"} {
		if err := g.loop.apply(sees(n, seen)); err != nil {
			t.Fatal(err)
		}
		if got := n.seen.Load(); got == nil || *got != seen {
			t.Fatalf("read %v after %s was applied", got, seen)
		}
	}
}

func TestAnOwnHooksRunIsRecordedOnlyWhenItChangedSomethingOrFailed(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	var found ownChange[*probe]
	var failure error
	h := g.sensor(n, does("try"), func(context.Context, *App, dispatch.Due) (ownChange[*probe], error) {
		return found, failure
	}, onStream("s"))
	ran := func(want string) {
		t.Helper()
		before := h.LastRun()
		_ = h.Act(context.Background(), dispatch.Due{})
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

func TestAHookIsTriggeredByEachOfItsTriggersWhileItsInForce(t *testing.T) {
	g := loaded(testApp(t))
	n, p, changing := probed(g), newPipeline(t.Context(), g.app), false
	h := g.sensor(n, does("try"), func(context.Context, *App, dispatch.Due) (ownChange[*probe], error) { return nil, nil },
		onStream("mail"), onStream("calls"), onStream("news").onlyWhile(func() bool { return changing }))
	triggers := func(stream, event string) bool {
		return slices.ContainsFunc(p.triggered(theOutside, stream, []occurrence.Observed{{ID: "1", Type: event, Stream: stream, At: time.Now()}}), func(d dispatch.Due) bool { return d.Hook() == h.Name() })
	}
	if !triggers("mail", "") || !triggers("calls", "") || triggers("elsewhere", "") || triggers("news", "") {
		t.Fatal("it isn't triggered by just the triggers in force")
	}
	if changing = true; !triggers("news", "") || !triggers("mail", "") {
		t.Fatal("it isn't triggered by one that came into force, beside the others")
	}
}

func TestANodeDroppedIsNoLongerToldRed(t *testing.T) {
	g := loaded(testApp(t))
	probed(g)
	n := Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: "probe failed"}, About: "probe", Red: true}}
	if err := g.loop.apply(n); err != nil {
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

func TestAReadingThatChangesNothingTriggersNothing(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	var named [][]string
	g.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		named = append(named, changed)
		return nil
	}, nil)
	for range 2 {
		if err := g.loop.apply(sees(n, "same")); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(named, [][]string{{"probe"}}) {
		t.Fatalf("named: %q", named)
	}
}

func TestTakingFilesInNamesWhatItAddsDropsAndChanges(t *testing.T) {
	a := testApp(t)
	g := loaded(a)
	var named [][]string
	g.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		named = append(named, changed)
		return nil
	}, nil)
	held := func() []string {
		t.Helper()
		named = nil
		if err := g.settle(context.Background()); err != nil {
			t.Fatal(err)
		}
		return slices.Concat(named...)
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
