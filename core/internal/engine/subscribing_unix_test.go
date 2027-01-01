//go:build unix

package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func listsDiffer(g *graph) (differ []string) {
	for n := range all[thing](g) {
		if g.subscribesAnew(n.Key()) {
			differ = append(differ, n.Key()+" has other subscriptions than its triggers ask for")
		}
		for _, e := range n.tendedBy().each {
			if !slices.Equal(e.puts.Wired().Hears, eachTriggerOf(evaluating.Now(e.hook.triggers))) {
				differ = append(differ, e.hook.Name()+" is subscribed to other inputs than it has")
			}
		}
	}
	for _, h := range g.sequencer.Subscribers() {
		if !g.stands(h) {
			differ = append(differ, h.Name()+" is gone and still subscribed")
		}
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
		p.sequencer.Gives(t.Context(), byHandNow(a.graph.dataFolder().looker)...)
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
