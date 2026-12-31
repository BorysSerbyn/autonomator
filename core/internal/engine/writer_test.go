package engine

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type probe struct {
	leafOfTheApp
	tending
	seen value[string]
}

func (*probe) Key() string  { return "probe" }
func (*probe) Name() string { return "probe" }

func (*probe) tend(*graph) {}

func sees(n *probe, what string) *changeOf[*probe] {
	return &changeOf[*probe]{n, func(n *probe) error { return n.seen.holds(what) }}
}

func probed(g *graph) *probe { return needed(g.app, &probe{}) }

func TestWhatTheWriterChangedIsThereOnceItReturns(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	for _, seen := range []string{"one", "two", "three"} {
		if err := g.writer.apply(sees(n, seen)); err != nil {
			t.Fatal(err)
		}
		if got := n.seen.Load(); got == nil || *got != seen {
			t.Fatalf("read %v after %s was applied", got, seen)
		}
	}
}

func TestAChangeThatWaitsIsAppliedBeforeTheNextPipeIsWorkedOut(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	for range 100 {
		if err := g.writer.apply(sees(n, "before")); err != nil {
			t.Fatal(err)
		}
		applied := make(chan error, 1)
		g.writer.betweenChanges(func() {
			go func() { applied <- g.writer.apply(sees(n, "meanwhile")) }()
			for g.writer.waiting.Load() == 0 {
				time.Sleep(time.Microsecond)
			}
		})
		var seen string
		g.writer.betweenChanges(func() { seen = *n.seen.Load() })
		if err := <-applied; err != nil || seen != "meanwhile" {
			t.Fatalf("the next pipe saw %q: %v", seen, err)
		}
	}
}

func TestAnOwnHooksRunIsRecordedOnlyWhenItChangedSomethingOrFailed(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	var found ownChange[*probe]
	var failure error
	h := g.sensor(n, does("try"), func(context.Context, *App, mainloop.Fired) (ownChange[*probe], error) {
		return found, failure
	}, onStream("s"))
	ran := func(want string) {
		t.Helper()
		before := h.last
		_ = ranOn(g, h)
		switch recorded := h.last != before; {
		case recorded != (want != ""):
			t.Fatalf("recorded %+v, want %q", h.last, want)
		case recorded && (h.whyFailed() != "") != (want == string(runstatus.OutcomeFailed)):
			t.Fatalf("it says it failed: %q, want %s", h.whyFailed(), want)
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
	n := probed(g)
	var changing value[bool]
	g.sensor(n, does("try"), func(context.Context, *App, mainloop.Fired) (ownChange[*probe], error) { return nil, nil },
		onStream("mail"), onStream("calls"), onStream("news").onlyWhile(evaluating.Of1(&changing, isKept)))
	triggers := func(stream, event string) bool {
		return len(given(g.triggersOn(n, stream), occurrence.Observed{ID: "1", Type: event, Stream: stream, At: time.Now()})) > 0
	}
	if !triggers("mail", "") || !triggers("calls", "") || triggers("elsewhere", "") || triggers("news", "") {
		t.Fatal("it isn't triggered by just the triggers in force")
	}
	if changing.Store(new(true)); !triggers("news", "") || !triggers("mail", "") {
		t.Fatal("it isn't triggered by one that came into force, beside the others")
	}
}

func TestANodeDroppedIsNoLongerToldRed(t *testing.T) {
	g := loaded(testApp(t))
	probed(g)
	n := Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: "probe failed"}, About: "probe", Red: true}}
	if err := g.writer.apply(n); err != nil {
		t.Fatal(err)
	}
	if told := toldRed(g); !slices.Equal(told, []string{"probe"}) {
		t.Fatalf("told red: %q", told)
	}
	hasParts(g, bootGraph)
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
	g.afterEachChange(func(changed []string, _ bool) {
		named = append(named, changed)
	})
	for range 2 {
		if err := g.writer.apply(sees(n, "same")); err != nil {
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
	g.afterEachChange(func(changed []string, _ bool) {
		named = append(named, changed)
	})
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
