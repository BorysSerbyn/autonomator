//go:build unix

package engine

import (
	"fmt"
	"os"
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
			if is, _ := g.listOf(h); !g.sequencer.HearsAlready(h, is) {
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
		worked(t, g.writer.applyAndAwait(t.Context(), &changeOf[*providerNode]{n, func(n *providerNode) error { n.paused.Store(off); return nil }}))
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
		if is, _ := g.listOf(h); !g.sequencer.HearsAlready(h, is) {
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
		worked(t, g.writer.applyAndAwait(t.Context(), &changeOf[*appNode]{n, func(*appNode) error {
			circles = so
			if i == 0 {
				g.listensFromNow(slices.Values([]thing{n}))
			}
			g.writer.says(change{piece, whoeverNamesIt})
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
