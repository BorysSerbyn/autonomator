//go:build unix

package engine

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func TestAnEventThatComesAsATriggerChangesIsHeardAndEveryListFollows(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"cal", "mail"} {
		addStream(t, a, name, "executable: ./watch\nmode: live\n", "true\n")
	}
	hearing := func(stream string) string {
		return "executable: ./act\nwrites: false\non: {stream: " + stream + "}\n"
	}
	addOnEvents(t, a, "hears", automations.ProgramFile, hearing("cal"), "cat >> got.jsonl\n")
	p := slowed(t, a, 400*time.Millisecond, "keep the subscriptions")
	path := Hooks.file(a.Layout, "hears")
	n := a.graph.automation("hears")
	var sent []string
	for i, stream := range []string{"mail", "cal", "mail"} {
		writeFile(t, path, hearing(stream))
		p.a.graph.asksFor(t.Context(), a.graph.dataFolder().looker)
		waitUntil(t, "its file to be taken in", func() bool { return n.runnable().On.Stream == stream && a.graph.needsTakenIn(n) == nil })
		x, err := a.InstalledAutomation("hears")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.graph.heeds(t.Context(), &trusted{Approvals: map[string]trust.Approval{n.Key(): x.Approval}, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprint(i)
		sent = append(sent, id)
		p.prints(stream, []occurrence.Observed{{ID: id, Type: "came", At: time.Now(), Stream: stream}})
		waitUntil(t, "the event as it changed to "+stream, func() bool { return len(gotEvents(a, "hears")) == len(sent) })
	}
	p.a.graph.Going.Wait()
	if differ := a.graph.inside().Differ(); len(differ) > 0 {
		t.Fatalf("lists that don't match the triggers:\n%s", strings.Join(differ, "\n"))
	}
}

func TestWhatIsTurnedOffHearsNothingUntilItsOnAgain(t *testing.T) {
	a := testApp(t)
	g := pipelineOf(t, a).a.graph
	n, ran := g.provider("test"), hooksThatRan(t, g)
	for _, off := range []*pause{{}, nil} {
		worked(t, g.appliesAndSettles(t.Context(), &changeOf[*providerNode]{n, func(w looper.Write, n *providerNode) error { n.paused.Store(w, off); return nil }}))
		g.Going.Wait()
		ran()
		worked(t, g.says(t.Context(), aCheck.to(g.theApp())))
		g.Going.Wait()
		if read := slices.Contains(ran(), n.check().Name()); read != (off == nil) {
			t.Errorf("as all was checked it was read %v, while turned off %v", read, off != nil)
		}
		if differ := g.inside().Differ(); len(differ) > 0 {
			t.Errorf("turned off %v, lists that don't match the triggers: %q", off != nil, differ)
		}
	}
}

func TestAThingIsListenedForInTheWriteThatMakesItAndNoMoreInTheOneThatTakesItAway(t *testing.T) {
	a := testApp(t)
	g := pipelineOf(t, a).a.graph
	runs := func(hooks ...*looper.Hook) {
		t.Helper()
		g.withNothingFollowing(func() {
			for _, h := range hooks {
				worked(t, g.run(t.Context(), h))
			}
		})
	}
	keeps, makes := hookNamed(g, looper.KeepsWhatShouldExist), hookNamed(g, "make what should exist")
	path := automations.PromptPath(a.Layout.Automations(), "standup")
	writeFile(t, path, standup)
	runs(g.dataFolder().looker, keeps, makes)
	of := g.automation("standup")
	if of == nil {
		t.Fatal("it isn't made")
	}
	for h := range of.Hooks() {
		if !g.inside().Subscribed(h) {
			t.Errorf("%s doesn't listen yet", h.Name())
		}
	}
	g.Going.Wait()
	worked(t, g.Heard(t.Context())(t.Context()))
	g.Going.Wait()
	must(t, os.Remove(path))
	worked(t, g.run(t.Context(), g.dataFolder().looker))
	g.Going.Wait()
	if hasFile(of) || g.automation("standup") != of {
		t.Fatalf("its file is taken in as gone: %t, and it stands: %t, so this tests nothing", !hasFile(of), g.automation("standup") == of)
	}
	g.withNothingFollowing(func() {
		worked(t, g.apply(&changeOf[*automation]{of, func(w looper.Write, n *automation) error { return n.restore(w, atomicfile.States{}, n.Key()) }}))
	})
	runs(keeps, makes)
	if left := g.inside().LeftBehind(); g.automation("standup") != nil || len(left) > 0 {
		t.Errorf("it's still there: %t, and %d of its hooks still listen", g.automation("standup") != nil, len(left))
	}
}

func TestWhatCameAndWentBeforeTheAppBeganIsNeverListenedFor(t *testing.T) {
	a := testApp(t)
	g, path := a.graph, automations.PromptPath(a.Layout.Automations(), "standup")
	writeFile(t, path, standup)
	worked(t, g.settle(t.Context()))
	of := g.automation("standup")
	if of == nil {
		t.Fatal("it isn't made")
	}
	must(t, os.Remove(path))
	worked(t, g.settle(t.Context()))
	worked(t, g.appliesAndSettles(t.Context(), &changeOf[*automation]{of, func(w looper.Write, n *automation) error { return n.restore(w, atomicfile.States{}, n.Key()) }}))
	if g.automation("standup") != nil {
		t.Fatal("it's still there, so this tests nothing")
	}
	pipelineOf(t, a)
	g.Going.Wait()
	if differ := g.inside().Differ(); len(differ) > 0 {
		t.Errorf("once the app began: %q", differ)
	}
}

func TestAHookLooksOnceAsTheAppBegins(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	told(t, a)
	b, g := NewApp(a.Layout, a.Plugins.Secrets), newGraph()
	endsBeforeItsFolder(t, g)
	ran := hooksThatRan(t, g)
	b.hold(g)
	told(t, b)
	worked(t, g.begins(t.Context())(t.Context()))
	g.Going.Wait()
	times := map[string]int{}
	for _, h := range ran() {
		times[h]++
	}
	for _, h := range []string{"run what automation backup missed", "end the runs of automation backup that a crash cut off", "prune the history of automation backup"} {
		if times[h] != 1 {
			t.Errorf("as the app began, it did this %d times: %s", times[h], h)
		}
	}
}

func TestEveryStreamAHookListensToIsTold(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addApp(t, a, "photos", "true\n", "true\n", true)
	addPlugin(t, a, "mail", "command: /bin/true\n")
	trustedProgram(t, a, "analysis", "needs: [photos]\n", "true\n")
	addOnEvents(t, a, "hears", automations.ProgramFile, "executable: ./act\nwrites: false\non: {stream: cal}\nrelies-on: [analysis]\n", "true\n")
	pipelineOf(t, a)
	g, told := a.graph, map[string]bool{}
	for n := range all[thing](g) {
		told[n.Key()] = true
		for _, name := range []string{theRuns, theUnfiled, theGaps, theJobs, looper.TheirTurns, stillOwes, theTick, itWentBack, looper.TheLastChanges, theNotices, looper.WhatExists, "what should exist", "what's asked to exist", "whose lists moved", "a change is over", looper.WhoListensToIt, "who hears what", whatIsThere, "what runs cost"} {
			told[looper.PartOf(n.Key(), name)] = true
		}
		eachStreamIn(reflect.ValueOf(n).Elem(), told)
	}
	for e := range g.Evaluated {
		told[e.Puts.Name()] = true
	}
	for _, wider := range g.withNothingFollowing(func() {
		worked(t, g.apply(&changeOf[*appNode]{g.theApp(), func(looper.Write, *appNode) error { g.Moved(slices.Collect(maps.Keys(told))...); return nil }}))
	}) {
		told[wider] = true
	}
	for hook, pieces := range g.inside().PiecesEachRestsOn() {
		for _, piece := range pieces {
			if !told[piece] {
				t.Errorf("%s listens to %q, which nothing tells", hook, piece)
			}
		}
	}
}

func eachStreamIn(in reflect.Value, told map[string]bool) {
	if in.Kind() == reflect.Slice && in.Type().Elem().Kind() == reflect.Pointer {
		for i := range in.Len() {
			eachStreamIn(in.Index(i).Elem(), told)
		}
	}
	if in.Kind() != reflect.Struct {
		return
	}
	if holds, is := reflect.NewAt(in.Type(), in.Addr().UnsafePointer()).Interface().(interface{ Triggers() []evaluating.Trigger }); is {
		for _, t := range holds.Triggers() {
			told[t.Piece] = true
		}
		return
	}
	for i := range in.NumField() {
		eachStreamIn(in.Field(i), told)
	}
}
