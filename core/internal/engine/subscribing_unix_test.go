//go:build unix

package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func evaluatorsDiffer(g *graph) (differ []string) {
	tells, pieces := g.theApp().tells.Load(), 0
	for _, e := range g.evaluated {
		if !slices.Equal(e.puts.Wired().Hears, inputsNow(e.hook)) {
			differ = append(differ, e.hook.Name()+" is subscribed to other inputs than it has")
		}
		for _, in := range inputsNow(e.hook) {
			if in.Output != nil {
				continue
			}
			if pieces++; !slices.Contains(tells.whoHears(in.Piece), mainloop.Hook(e.hook)) {
				differ = append(differ, fmt.Sprintf("%s doesn't hear %s", e.hook.Name(), in.Piece))
			}
		}
	}
	if tells != nil {
		for _, hooks := range tells.of {
			pieces -= len(hooks)
		}
	}
	if pieces < 0 {
		differ = append(differ, "an evaluator that's gone still hears the state")
	}
	return differ
}

func listsDiffer(g *graph) (differ []string) {
	differ = evaluatorsDiffer(g)
	each := []string{string(stateChanges), whatsAskedFor}
	for n := range all[thing](g) {
		for _, s := range n.tendedBy().streams {
			each = append(each, s.Name)
		}
	}
	for _, stream := range each {
		var want []*trigger
		for h := range g.hooks {
			want = append(want, h.on(stream)...)
		}
		list := g.subscribedTo(stream).list.Load()
		if list == nil {
			if len(want) > 0 {
				differ = append(differ, stream+" has no list")
			}
			continue
		}
		var have []*trigger
		for _, ts := range list.to {
			have = append(have, ts...)
		}
		for _, t := range want {
			if !slices.ContainsFunc(have, t.is) {
				differ = append(differ, fmt.Sprintf("%s lacks %s", stream, t.hook.Name()))
			}
		}
		for _, t := range have {
			if !slices.ContainsFunc(want, t.is) {
				differ = append(differ, fmt.Sprintf("%s still has %s", stream, t.hook.Name()))
			}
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
	p := slowed(t, a, 400*time.Millisecond, "keep the subscribers")
	path := Hooks.file(a.Layout, "hears")
	n := a.graph.automation("hears")
	var sent []string
	for i, stream := range []string{"mail", "cal", "mail"} {
		writeFile(t, path, hearing(stream))
		p.loop.Gives(t.Context(), byHandNow(a.graph.dataFolder().looker)...)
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
	p.loop.Going.Wait()
	if differ := listsDiffer(a.graph); len(differ) > 0 {
		t.Fatalf("lists that don't match the triggers:\n%s", strings.Join(differ, "\n"))
	}
}
