//go:build unix

package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func listsDiffer(g *graph) (differ []string) {
	on := map[string][]trigger{}
	for h := range g.hooks {
		for _, t := range h.on() {
			on[t.stream] = append(on[t.stream], t)
		}
	}
	for _, n := range all[thing](g) {
		for _, s := range n.tendedBy().streams {
			on[s.Name] = append(on[s.Name], []trigger{}...)
		}
	}
	for stream, want := range on {
		list := g.subscribedTo(stream).list.Load()
		if list == nil {
			if len(want) > 0 {
				differ = append(differ, stream+" has no list")
			}
			continue
		}
		var have []trigger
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
	p := pipelineOf(t, a)
	p.disp.Run = func(ctx context.Context, d dispatch.Due) error {
		if strings.HasPrefix(d.Hook(), "keep who hears") {
			time.Sleep(400 * time.Millisecond)
		}
		return p.run(ctx, d)
	}
	a.graph.writer.onEachChange(nil, p.runAndWait)
	path := Hooks.file(a.Layout, "hears")
	n := a.graph.automation("hears")
	var sent []string
	for i, stream := range []string{"mail", "cal", "mail"} {
		writeFile(t, path, hearing(stream))
		if err := a.graph.run(t.Context(), a.graph.dataFolder().looker); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "its file to be taken in", func() bool { return n.runnable().On.Stream == stream })
		x, err := a.InstalledAutomation("hears")
		if err != nil {
			t.Fatal(err)
		}
		if err := a.graph.writer.apply(&trusted{Approvals: map[string]trust.Approval{n.Key(): x.Approval}, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprint(i)
		sent = append(sent, id)
		p.heard(t.Context(), stream, []occurrence.Observed{{ID: id, Type: "came", At: time.Now(), Stream: stream}})
		waitUntil(t, "the event as it changed to "+stream, func() bool { return len(gotEvents(a, "hears")) == len(sent) })
	}
	p.disp.Wait()
	if differ := listsDiffer(a.graph); len(differ) > 0 {
		t.Fatalf("lists that don't match the triggers:\n%s", strings.Join(differ, "\n"))
	}
}
