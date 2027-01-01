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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func listsDiffer(g *graph) (differ []string) {
	for n := range all[thing](g) {
		hooks := slices.Collect(n.itsHooks)
		for _, e := range n.tendedBy().each {
			hooks = append(hooks, e.hook, e.stream)
		}
		for _, h := range hooks {
			if is := g.listOf(h); !g.sequencer.HearsAlready(h, is.hears) {
				differ = append(differ, h.Name()+" has other subscriptions than its triggers ask for")
			}
		}
	}
	for _, h := range g.sequencer.Subscribers(g.standsNoMore) {
		differ = append(differ, h.Name()+" is gone and still subscribed")
	}
	return differ
}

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
		if err := a.graph.writer.apply(&trusted{Approvals: map[string]trust.Approval{n.Key(): x.Approval}, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprint(i)
		sent = append(sent, id)
		p.prints(stream, []occurrence.Observed{{ID: id, Type: "came", At: time.Now(), Stream: stream}})
		waitUntil(t, "the event as it changed to "+stream, func() bool { return len(gotEvents(a, "hears")) == len(sent) })
	}
	p.sequencer.Going.Wait()
	if differ := listsDiffer(a.graph); len(differ) > 0 {
		t.Fatalf("lists that don't match the triggers:\n%s", strings.Join(differ, "\n"))
	}
}

func TestWhatIsTurnedOffHearsNothingUntilItsOnAgain(t *testing.T) {
	a := testApp(t)
	g := pipelineOf(t, a).a.graph
	n, ran := g.provider("test"), hooksThatRan(t, g)
	for _, off := range []*pause{{}, nil} {
		worked(t, g.appliesAndSettles(t.Context(), &changeOf[*providerNode]{n, func(n *providerNode) error { n.paused.Store(off); return nil }}))
		g.sequencer.Going.Wait()
		ran()
		worked(t, g.says(t.Context(), theAppStarted.to(g.theApp())))
		g.sequencer.Going.Wait()
		if read := slices.Contains(ran(), n.check().Name()); read != (off == nil) {
			t.Errorf("as the app started it was read %v, while turned off %v", read, off != nil)
		}
		if differ := listsDiffer(g); len(differ) > 0 {
			t.Errorf("turned off %v, lists that don't match the triggers: %q", off != nil, differ)
		}
	}
}

func TestAThingIsListenedForInTheWriteThatMakesItAndNoMoreInTheOneThatTakesItAway(t *testing.T) {
	a := testApp(t)
	g := pipelineOf(t, a).a.graph
	runs := func(hooks ...Hook) {
		t.Helper()
		g.withNothingFollowing(func() {
			for _, h := range hooks {
				worked(t, g.run(t.Context(), h))
			}
		})
	}
	path := automations.PromptPath(a.Layout.Automations(), "standup")
	writeFile(t, path, standup)
	runs(g.dataFolder().looker, g.theApp().decider, g.theApp().maker)
	of := g.automation("standup")
	if of == nil {
		t.Fatal("it isn't made")
	}
	for h := range of.itsHooks {
		if is := g.listOf(h); !g.sequencer.HearsAlready(h, is.hears) {
			t.Errorf("%s doesn't listen yet", h.Name())
		}
	}
	g.sequencer.Going.Wait()
	must(t, os.Remove(path))
	worked(t, g.run(t.Context(), g.dataFolder().looker))
	g.sequencer.Going.Wait()
	if hasFile(of) || g.automation("standup") != of {
		t.Fatalf("its file is taken in as gone: %t, and it stands: %t, so this tests nothing", !hasFile(of), g.automation("standup") == of)
	}
	g.withNothingFollowing(func() {
		worked(t, g.writer.apply(&changeOf[*automation]{of, func(n *automation) error { return n.restore(atomicfile.States{}, n.Key()) }}))
	})
	runs(g.theApp().decider, g.theApp().maker)
	if left := g.sequencer.Subscribers(g.standsNoMore); g.automation("standup") != nil || len(left) > 0 {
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
	worked(t, g.appliesAndSettles(t.Context(), &changeOf[*automation]{of, func(n *automation) error { return n.restore(atomicfile.States{}, n.Key()) }}))
	if g.automation("standup") != nil {
		t.Fatal("it's still there, so this tests nothing")
	}
	pipelineOf(t, a)
	g.sequencer.Going.Wait()
	if differ := listsDiffer(g); len(differ) > 0 {
		t.Errorf("once the app began: %q", differ)
	}
}

func TestListsThatCouldntBeRenewedAreOnceTheyCan(t *testing.T) {
	a := testApp(t)
	g := pipelineOf(t, a).a.graph
	n, piece, circles := g.theApp(), partOf(theAppsKey, "whether it goes in a circle"), false
	var other *evaluating.Output[int]
	one := g.evaluator(n, "one", evaluating.Of1(evaluating.Each(evaluating.State(piece, func() bool { return circles }), func(so bool) (each []evaluating.Input[int]) {
		if so {
			each = append(each, other)
		}
		return each
	}), func(all []int) int { return len(all) }))
	other = g.evaluator(n, "other", evaluating.Of1(one, func(is int) int { return is }))
	for i, so := range []bool{false, true, false} {
		worked(t, g.appliesAndSettles(t.Context(), &changeOf[*appNode]{n, func(*appNode) error {
			circles = so
			if i == 0 {
				g.listensFromNow(slices.Values([]thing{n}))
			}
			g.state.Moved(piece)
			return nil
		}}))
		g.sequencer.Going.Wait()
		if failed, differ := n.keeper.whyFailed(), listsDiffer(g); (failed != "") != so || (len(differ) > 0) != so {
			t.Fatalf("in a circle %v: %q, lists that don't match: %q", so, failed, differ)
		}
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
	g.sequencer.Going.Wait()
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
		for _, name := range []string{theRuns, theUnfiled, theGaps, theJobs, stillOwes, theTick, theLastChanges, theNotices, whatExists, whatShouldExist, whatsAskedToExist, whoseListsMoved, aChangeIsOver, itsListeners, whoHearsWhat, readWholeAgain, "what runs cost"} {
			told[partOf(n.Key(), name)] = true
		}
		holds := []reflect.Value{reflect.ValueOf(n).Elem()}
		for _, s := range n.tendedBy().streams {
			holds = append(holds, reflect.ValueOf(s).Elem())
			told[partOf(n.Key(), logOf(s.Name))], told[partOf(n.Key(), howFarGoes(s.Name))] = true, true
		}
		if s, is := n.(*Stream); is {
			told[partOf(n.Key(), logOf(s.name))], told[partOf(n.Key(), howFarGoes(s.name))] = true, true
		}
		for _, in := range holds {
			eachStreamIn(in, told)
		}
	}
	for _, e := range g.evaluated {
		told[e.puts.Name()] = true
	}
	for _, wider := range g.withNothingFollowing(func() {
		worked(t, g.writer.apply(&changeOf[*appNode]{g.theApp(), func(*appNode) error { g.state.Moved(slices.Collect(maps.Keys(told))...); return nil }}))
	}) {
		told[wider] = true
	}
	hooks := slices.Collect(g.hooks)
	for _, e := range g.evaluated {
		hooks = append(hooks, e.hook)
	}
	for _, h := range hooks {
		is := g.listOf(h)
		for _, topic := range is.hears {
			if topic.From == stateChanges {
				is.restsOn = append(is.restsOn, topic.What)
			}
		}
		for _, stream := range is.restsOn {
			if !told[stream] {
				t.Errorf("%s listens to %q, which nothing tells", h.Name(), stream)
			}
		}
	}
}

func eachStreamIn(in reflect.Value, told map[string]bool) {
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
