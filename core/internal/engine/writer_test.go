package engine

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

type probe struct {
	leafOfTheApp
	tending
	seen looper.Value[string]
}

func (*probe) Key() string  { return "probe" }
func (*probe) Name() string { return "probe" }

func (*probe) Tend() {}

func sees(n *probe, what string) *changeOf[*probe] {
	return &changeOf[*probe]{n, func(w looper.Write, n *probe) error { return n.seen.Holds(w, what) }}
}

func probed(g *graph) *probe { return needed(g.app, &probe{}) }

func TestWhatTheWriterChangedIsThereOnceItReturns(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	for _, seen := range []string{"one", "two", "three"} {
		if err := g.apply(sees(n, seen)); err != nil {
			t.Fatal(err)
		}
		if got := n.seen.Load(); got == nil || *got != seen {
			t.Fatalf("read %v after %s was applied", got, seen)
		}
	}
}

func TestANodeDroppedIsNoLongerToldRed(t *testing.T) {
	g := loaded(testApp(t))
	probed(g)
	n := Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: "probe failed"}, About: "probe", Red: true}}
	if err := g.apply(n); err != nil {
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
	g.afterEachChange(func(changed []string) {
		named = append(named, changed)
	})
	for range 2 {
		if err := g.apply(sees(n, "same")); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(named, [][]string{{"probe: seen", "probe", "core: what's asked to exist"}}) {
		t.Fatalf("named: %q", named)
	}
}

func TestTakingFilesInNamesWhatItAddsDropsAndChanges(t *testing.T) {
	a := testApp(t)
	g := loaded(a)
	var named [][]string
	g.afterEachChange(func(changed []string) {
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
