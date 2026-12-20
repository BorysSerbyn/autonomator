package engine

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type probe struct {
	kindless
	seen atomic.Pointer[string]
}

func (*probe) Key() string                 { return "probe" }
func (*probe) Name() string                { return "probe" }
func (*probe) Problems() []problem.Problem { return nil }

func probed(g *graph) *probe { return g.hold(&probe{}).(*probe) }

func TestWhatASubmitChangedIsThereOnceItReturns(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	for _, seen := range []string{"one", "two", "three"} {
		if err := g.loop.submit(&sensing, Changes{Mutations: []Mutation{foundOn(n, &n.seen, seen)}}); err != nil {
			t.Fatal(err)
		}
		if got := n.seen.Load(); got == nil || *got != seen {
			t.Fatalf("read %v after submitting %s", got, seen)
		}
	}
}

func TestAComponentThatBreaksItsFlowFailsAndChangesNothing(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	told := func(context.Context, dispatch.Due, func(Changes) error) error { return nil }
	for _, c := range []struct {
		owner   hookOwner
		changes Changes
	}{
		{&Reporter{component: component{newHook("tells and writes", onStream("s"), told)}}, Changes{Mutations: []Mutation{foundOn(n, &n.seen, "x")}}},
		{&Sensor{component{newHook("senses and tells", onStream("s"), told)}}, Changes{Notifications: []Notification{{Notification: notifications.Notification{Title: "hi"}}}}},
		{&Actuator{component: component{newHook("acts and writes", onStream("s"), told)}}, Changes{Mutations: []Mutation{foundOn(n, &n.seen, "x")}}},
	} {
		h := c.owner.ownHooks()[0]
		h.act = func(_ context.Context, _ dispatch.Due, submit func(Changes) error) error {
			return submit(c.changes)
		}
		g.hold(c.owner)
		_, err := g.runOwn(context.Background(), c.owner, h, dispatch.Due{})
		if !errors.Is(err, errBrokeItsFlow) || n.seen.Load() != nil || len(g.inbox().kept().Notifications) > 0 {
			t.Errorf("%s: %v", h.Name, err)
		}
		if run := h.LastRun(); run == nil || run.Outcome != runstatus.OutcomeFailed {
			t.Errorf("%s: its run %+v", h.Name, run)
		}
	}
}

func TestAComponentsRunIsRecordedOnlyWhenItChangedSomethingOrFailed(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	var found Mutation
	var failure error
	s := g.sensor("try", onStream("s"), func(context.Context, *App, dispatch.Due) ([]Mutation, error) {
		if found != nil {
			return []Mutation{found}, failure
		}
		return nil, failure
	})
	g.hold(s)
	ran := func(want string) {
		t.Helper()
		before := s.hook.LastRun()
		_, _ = g.runOwn(context.Background(), s, s.hook, dispatch.Due{})
		after := s.hook.LastRun()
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
	found = foundOn(n, &n.seen, "seen")
	ran(string(runstatus.OutcomeSuccess))
}

func TestAProblemIsToldAgainOnceItsNodeWasDroppedAndCameBackRed(t *testing.T) {
	g := loaded(testApp(t))
	red := func() int {
		t.Helper()
		n := Notification{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: "probe failed"}, Problem: "probe"}
		if err := g.loop.submit(&reporting, Changes{Notifications: []Notification{n}}); err != nil {
			t.Fatal(err)
		}
		return len(g.inbox().kept().Notifications)
	}
	probed(g)
	if first, again := red(), red(); first != 1 || again != 1 {
		t.Fatal("a red is told once while it's open")
	}
	g.mu.Lock()
	g.drop("probe")
	g.mu.Unlock()
	probed(g)
	if red() != 2 {
		t.Fatal("a node that came back red after it was dropped isn't told")
	}
}

func TestANoticeTheInboxAlreadyHasChangesNothing(t *testing.T) {
	g := loaded(testApp(t))
	probed(g)
	var sames []bool
	g.loop.onEachChange(func(_ []string, same bool) func(context.Context) error {
		sames = append(sames, same)
		return nil
	}, nil, nil)
	n := Notification{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: "probe failed"}, Problem: "probe"}
	for range 2 {
		if err := g.loop.submit(&reporting, Changes{Notifications: []Notification{n}}); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(sames, []bool{false, true}) {
		t.Fatalf("a red told twice changed memory each time: %v", sames)
	}
}

func TestAReadingThatChangesNothingWakesNothing(t *testing.T) {
	g := loaded(testApp(t))
	n := probed(g)
	var woken [][]string
	g.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		woken = append(woken, changed)
		return nil
	}, nil, nil)
	for range 2 {
		if err := g.loop.submit(&sensing, Changes{Mutations: []Mutation{foundOn(n, &n.seen, "same")}}); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(woken, [][]string{{"probe"}, nil}) {
		t.Fatalf("woken: %q", woken)
	}
}
