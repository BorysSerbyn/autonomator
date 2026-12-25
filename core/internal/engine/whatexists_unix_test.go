//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const standup = "---\nautonomator.schedule: \"0 9 * * *\"\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n"

func TestANeedNotReadYetLetsNothingRunOrBeTrusted(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "bridge", "true\n", "true\n", true)
	trustedProgram(t, a, "backup", "needs: [bridge]\nschedule: \"0 9 * * *\"\neach-run: stands-alone\n", "true\n")
	missedAt(t, a, "backup", time.Now().Add(-time.Hour))
	if err := a.change(&catchUpRequested{Name: "backup", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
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
	must(g.run(ctx, n.takers()...))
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
	if err := g.mayCatchUp(n.runnable()); err == nil || !strings.Contains(err.Error(), "catching up already") {
		t.Errorf("asked to catch up while it does: %v", err)
	}
	if due := n.nextToCatchUp(); len(due) != 0 || n.gaps.CatchingUp() == nil {
		t.Errorf("its catch-up doesn't wait for the app it needs to be read: %+v", due)
	}
	must(g.settle(ctx))
	if due := n.nextToCatchUp(); len(due) != 1 {
		t.Errorf("once the app is read, its catch-up goes on with %+v", due)
	}
	if _, err := g.review(Hooks, "backup"); err != nil || !n.assess().runs() {
		t.Fatalf("once it's read, it runs: %v, and its review: %v", n.assess().runs(), err)
	}
}

func TestAStreamNotReadYetHoldsNeitherARunByHandNorACatchUp(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "mail", "executable: ./watch\nmode: live\n", "true\n")
	addApp(t, a, "bridge", "true\n", "true\n", true)
	const does = "executable: ./act\nwrites: false\neach-run: stands-alone\non: {stream: mail}\n"
	addOnEvents(t, a, "on-mail", "routine.yaml", does, "true\n")
	addOnEvents(t, a, "needs-more", "routine.yaml", does+"needs: [bridge]\n", "true\n")
	a.graph.savedAtStop()

	g, ctx := a.loadSaved(), t.Context()
	if err := errors.Join(g.makeWhatShouldExist(ctx), g.run(ctx, g.dataFolder().looker), g.makeWhatShouldExist(ctx)); err != nil {
		t.Fatal(err)
	}
	for name, unread := range map[string]string{"on-mail": "", "needs-more": "the app bridge isn't read yet"} {
		n := g.automation(name)
		if err := g.run(ctx, n.takers()...); err != nil {
			t.Fatal(err)
		}
		if err := g.unready(n); err == nil {
			t.Fatalf("%s: everything is read, so this tests nothing", name)
		}
		run := (&automationRun{g: g, n: n, def: n.runnable(), dryRun: true, log: os.Stderr}).run(ctx)
		for asked, err := range map[string]error{"a run by hand": run, "a catch-up": g.mayCatchUp(n.runnable())} {
			if unread == "" && err != nil && strings.Contains(err.Error(), "read yet") || unread != "" && (err == nil || err.Error() != unread) {
				t.Errorf("%s: %s: %v, not %q", name, asked, err, unread)
			}
		}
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
	if err := g.unready(g.automation("sorter")); err != nil || judged == 0 {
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

func TestACreateThatsRefusedPausesNothing(t *testing.T) {
	a := testApp(t)
	path, from := automations.PromptPath(a.Layout.Automations(), "standup"), filepath.Join(t.TempDir(), "standup.prompt")
	writeFile(t, from, standup)
	writeFile(t, path, standup)
	told(t, a)
	setEnabled(t, a, "standup", true)
	a = a.reloaded(t)
	kept := a.graph.automation("standup")
	if !kept.enabled() {
		t.Fatal("one resumed, and nothing else, is paused again at a restart")
	}
	away := func() {
		t.Helper()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		told(t, a)
	}
	away()
	writeFile(t, Apps.file(a.Layout, "standup"), "start: ./start\n")
	if _, err := a.Add(t.Context(), Hooks, "standup", from, false); err == nil {
		t.Fatal("a name that's taken was given")
	}
	if err := os.RemoveAll(filepath.Dir(Apps.file(a.Layout, "standup"))); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, standup)
	told(t, a)
	if !kept.enabled() {
		t.Fatal("a create that was refused paused what's kept")
	}
	away()
	if _, err := a.Add(t.Context(), Hooks, "standup", from, false); err != nil || kept.enabled() {
		t.Fatalf("one created over what's kept: enabled %v, %v", kept.enabled(), err)
	}
}

func TestACommandsWriteIsTakenInWhateverTheFilesClockSays(t *testing.T) {
	a := testApp(t)
	path, config := automations.PromptPath(a.Layout.Automations(), "standup"), a.Layout.Config()
	writeFile(t, path, standup)
	writeFile(t, config, "settings:\n  history.retention-days: 41\n")
	told(t, a)
	unseen := func(path, from, to string) func() error {
		return func() error {
			info, err := os.Stat(path)
			raw, unread := os.ReadFile(path)
			return errors.Join(err, unread, os.WriteFile(path, []byte(strings.Replace(string(raw), from, to, 1)), 0o600), os.Chtimes(path, info.ModTime(), info.ModTime()))
		}
	}
	if err := a.writesFile(t.Context(), &fileWritten{
		write: unseen(path, "It went.", "It done."),
		of:    func(g *graph) hasAFile { return g.automation("standup") },
		taken: func(g *graph) error { return g.takenIn(Hooks, "standup") },
	}); err != nil || !strings.Contains(a.graph.automation("standup").defined().Source(), "It done.") {
		t.Fatalf("done, with the old definition held: %v", err)
	}
	if err := a.writesConfig(unseen(config, "41", "42")); err != nil || a.Settings().Int("history.retention-days") != 42 {
		t.Fatalf("done, with the old config held: %v", err)
	}
	ended, end := context.WithCancel(t.Context())
	end()
	a.graph.loop.running = func(ctx context.Context, _ []dispatch.Due) error { return ctx.Err() }
	if err := a.writesTheConfig(ended, unseen(config, "42", "43")); err == nil {
		t.Fatal("done, with nothing taken in")
	}
}

func TestWhatChangesTogetherIsShownOnceAllTakenIn(t *testing.T) {
	a := testApp(t)
	g, dir := a.graph, a.Layout.Automations()
	write := func(names ...string) {
		for _, name := range names {
			writeFile(t, automations.PromptPath(dir, name), standup)
		}
	}
	write("standup", "torn")
	told(t, a)
	g.automation("torn").taken.Store(&fileTaken{again: true})
	shown := 0
	g.loop.onEachChange(func(_ []string, judge bool) func(context.Context) error {
		if judge {
			shown++
		}
		return nil
	}, nil, nil)
	for _, c := range []struct {
		what   string
		change func()
	}{
		{"one broken", func() { writeFile(t, automations.PromptPath(dir, "standup"), "---\ntools: [\n---\nGo.\n") }},
		{"several dropped", func() { write("one", "two", "three") }},
		{"some gone, one new", func() {
			if err := errors.Join(os.Remove(automations.PromptPath(dir, "one")), os.Remove(automations.PromptPath(dir, "two"))); err != nil {
				t.Fatal(err)
			}
			write("four")
		}},
	} {
		c.change()
		if shown = 0; g.run(t.Context(), g.dataFolder().looker) != nil || g.makeWhatShouldExist(t.Context()) != nil || shown != 0 {
			t.Errorf("%s: shown %d times before it's taken in", c.what, shown)
		}
		var takers []*Hook
		for _, n := range all[*automation](g) {
			if _, there := n.untaken(); there && n.name != "torn" {
				takers = append(takers, n.takers()...)
			}
		}
		if err := g.run(t.Context(), takers...); err != nil {
			t.Fatal(err)
		}
		var checkers []*Hook
		for _, n := range all[*automation](g) {
			if n.unchecked() != nil {
				checkers = append(checkers, n.checker)
			}
		}
		if len(checkers) > 0 && shown != 0 {
			t.Errorf("%s: shown %d times before what it runs with is checked", c.what, shown)
		}
		if err := g.run(t.Context(), checkers...); err != nil || shown != 1 {
			t.Errorf("%s: shown %d times as %d were taken in and %d checked: %v", c.what, shown, len(takers), len(checkers), err)
		}
		if err := g.settle(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWhatWaitedForAFilePutBackIsStillShown(t *testing.T) {
	a := testApp(t)
	g, dir := a.graph, a.Layout.Automations()
	for _, name := range []string{"one", "two"} {
		writeFile(t, automations.PromptPath(dir, name), standup)
	}
	told(t, a)
	shown := 0
	g.loop.onEachChange(func(_ []string, judge bool) func(context.Context) error {
		if judge {
			shown++
		}
		return nil
	}, nil, nil)
	two := automations.PromptPath(dir, "two")
	was, err := os.Stat(two)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		writeFile(t, automations.PromptPath(dir, name), standup+"More.\n")
	}
	err = g.run(t.Context(), append([]*Hook{g.dataFolder().looker}, g.automation("one").takers()...)...)
	if err != nil || shown != 0 {
		t.Fatalf("shown %d times with one still waiting: %v", shown, err)
	}
	writeFile(t, two, standup)
	if err := errors.Join(os.Chtimes(two, was.ModTime(), was.ModTime()), g.run(t.Context(), g.dataFolder().looker)); err != nil || shown != 1 {
		t.Fatalf("shown %d times once nothing waits: %v", shown, err)
	}
}

func TestAChangedFileWakesOnlyItsOwnThing(t *testing.T) {
	a := testApp(t)
	g, p := a.graph, newPipeline(t.Context(), a)
	for _, name := range []string{"one", "two", "three"} {
		writeFile(t, automations.PromptPath(a.Layout.Automations(), name), standup)
	}
	told(t, a)
	woken := func() (names []string) {
		for _, d := range p.ownDues(stateChanges, []occurrence.Observed{{ID: "1", Type: g.dataFolder().Key(), Stream: stateChanges, At: time.Now()}}) {
			names = append(names, d.Hook())
		}
		return names
	}
	if names := woken(); len(names) != 0 {
		t.Fatalf("woken with nothing to take in: %q", names)
	}
	writeFile(t, automations.PromptPath(a.Layout.Automations(), "two"), standup+"More.\n")
	if err := g.run(t.Context(), g.dataFolder().looker); err != nil {
		t.Fatal(err)
	}
	if names := woken(); !slices.Equal(names, []string{"take in the file of automation two"}) {
		t.Fatalf("woken: %q", names)
	}
}

func TestWhatOnlyADeletedAutomationsRunNeededGoesAsTheRunEnds(t *testing.T) {
	a := testApp(t)
	path := trustedProgram(t, a, "backup", "needs: [ghost]\n", "true\n").Path()
	g, n := a.graph, a.graph.automation("backup")
	run := history.Entry{Run: runstatus.Run{ID: "backup/2026-01-01T000000Z", Hook: "backup", StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}}
	n.started(run.ID, n.definition.Load())
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	if !g.has("app:ghost") {
		t.Fatal("what the run needs went as it ran")
	}
	var heard []string
	g.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		heard = append(heard, changed...)
		return nil
	}, nil, nil)
	if err := g.loop.apply(&ranEnded{Entry: run}); err != nil || !slices.Contains(heard, answers) {
		t.Fatalf("its end told %q: %v", heard, err)
	}
	if err := g.settle(t.Context()); err != nil || g.has("app:ghost") {
		t.Fatalf("what only it needed is still there: %v", err)
	}
}
