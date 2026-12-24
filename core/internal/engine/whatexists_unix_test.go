//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
)

const standup = "---\nautonomator.schedule: \"0 9 * * *\"\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n"

func TestANeedNotReadYetLetsNothingRunOrBeTrusted(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "bridge", "true\n", "true\n", true)
	trustedProgram(t, a, "backup", "needs: [bridge]\nschedule: \"0 9 * * *\"\n", "true\n")
	a.graph.savedAtStop()

	g, ctx := a.loadSaved(), t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(g.makeWhatShouldExist(ctx))
	must(g.run(ctx, g.dataFolder().looker))
	must(g.makeWhatShouldExist(ctx))
	n := g.automation("backup")
	for _, h := range n.ownHooks() {
		if h.takes {
			must(g.run(ctx, h))
		}
	}
	_, trusts := g.review(Hooks, "backup")
	runs := (&automationRun{g: g, n: n, def: n.runnable(), log: os.Stderr}).run(ctx)
	for asked, err := range map[string]error{"trusted": trusts, "run": runs} {
		if err == nil || !strings.Contains(err.Error(), "bridge isn't read yet") {
			t.Errorf("%s before the app it needs is read: %v", asked, err)
		}
	}
	if n.assess().runs() {
		t.Error("it's given to the clock before the app it needs is read")
	}
	must(g.settle(ctx))
	if _, err := g.review(Hooks, "backup"); err != nil || !n.assess().runs() {
		t.Fatalf("once it's read, it runs: %v, and its review: %v", n.assess().runs(), err)
	}
}

func TestAThingAddedByHandOrByCommandEndsUpTheSame(t *testing.T) {
	from := filepath.Join(t.TempDir(), "standup.prompt")
	writeFile(t, from, standup)
	byCommand, byHand := testApp(t), testApp(t)
	if _, err := byCommand.Add(context.Background(), Hooks, "standup", from, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, automations.PromptPath(byHand.Layout.Automations(), "standup"), standup)
	told(t, byHand)
	is := func(a *App) string {
		t.Helper()
		saved := ok(json.Marshal(a.graph.automation("standup").saved()))(t)
		row := ok(json.Marshal(judgedStatus(t, a, time.Now()).Row("standup")))(t)
		return strings.ReplaceAll(string(saved)+string(row), filepath.Dir(a.Layout.Config()), "")
	}
	if command, hand := is(byCommand), is(byHand); command != hand || byHand.graph.automation("standup").enabled() {
		t.Fatalf("by command:\n%s\nby hand:\n%s", command, hand)
	}
}

func TestACommandSaysSoWhenWhatItWroteCantBeTakenIn(t *testing.T) {
	a := testApp(t)
	err := a.writesFile(t.Context(), &fileWritten{
		write: func() error {
			writeFile(t, automations.PromptPath(a.Layout.Automations(), "standup"), "---\ntools: [\n---\nGo.\n")
			return nil
		},
		taken: func(g *graph) error { return g.takenIn(Hooks, "standup") },
	})
	if err == nil || !strings.Contains(err.Error(), "its file is written, but") || !strings.Contains(err.Error(), "doesn't load") {
		t.Fatalf("it says %v", err)
	}
}

func TestANameIsTakenOnceItsFileIsSeen(t *testing.T) {
	a := testApp(t)
	path := automations.PromptPath(a.Layout.Automations(), "standup")
	writeFile(t, path, standup)
	if err := a.graph.run(t.Context(), a.graph.dataFolder().looker); err != nil {
		t.Fatal(err)
	}
	if err := a.graph.asItWas(Hooks, "standup", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("one created over a file not taken in yet: %v", err)
	}
}

func TestThingsDroppedTogetherNeverSayTheOthersAreMissing(t *testing.T) {
	from, to := testApp(t), testApp(t)
	addApp(t, from, "bridge", "true\n", "true\n", false)
	addStream(t, from, "mail", "executable: ./watch\nmode: live\nevents: {came: Mail came}\n", "true\n")
	addOnEvents(t, from, "sorter", "program.yaml", "executable: ./act\nwrites: false\nneeds: [bridge]\non: {stream: mail}\n", "true\n")
	if err := os.CopyFS(filepath.Dir(to.Layout.Automations()), os.DirFS(filepath.Dir(from.Layout.Automations()))); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	for _, s := range stores {
		if err := os.CopyFS(s.folder(to.Layout), os.DirFS(s.folder(from.Layout))); err != nil && !os.IsExist(err) {
			t.Fatal(err)
		}
	}
	g, judged := to.graph, 0
	g.loop.onEachChange(func([]string, bool) func(context.Context) error {
		s, err := g.snapshot(time.Now(), StatusQuery{})
		if err != nil {
			t.Error(err)
			return nil
		}
		for _, r := range s.Rows {
			judged++
			for _, p := range r.Problems {
				if strings.Contains(p.Text, "isn't installed") || strings.Contains(p.Text, "isn't read yet") || strings.Contains(p.Text, "no stream") {
					t.Errorf("%s says %q", r.Name, p.Text)
				}
			}
		}
		return nil
	}, nil, nil)
	if err := g.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := g.unready(g.automation("sorter").needs()); err != nil || judged == 0 {
		t.Fatalf("judged %d times: %v", judged, err)
	}
}

func TestAFolderThatCantBeReadKeepsWhatItHeldAndStopsNoCommand(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "bridge", "true\n", "true\n", true)
	trustedProgram(t, a, "backup", "needs: [bridge]\n", "true\n")
	folder := Apps.folder(a.Layout)
	if err := os.Chmod(folder, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })

	from := filepath.Join(t.TempDir(), "standup.prompt")
	writeFile(t, from, standup)
	if _, err := a.Add(t.Context(), Hooks, "standup", from, false); err != nil {
		t.Fatalf("a prompt can't be added: %v", err)
	}
	bridge := a.graph.externalApp("bridge")
	if ps := a.graph.dataFolder().TendingProblems(); len(ps) != 1 || !hasFile(bridge) || !a.graph.automation("backup").assess().runs() {
		t.Fatalf("the data folder says %v, the app is there: %v", ps, hasFile(bridge))
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.graph.settle(t.Context()); err != nil || len(a.graph.dataFolder().TendingProblems()) != 0 {
		t.Fatalf("once it can be read: %v", err)
	}
}
