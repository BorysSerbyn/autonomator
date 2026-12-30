//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime/pprof"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const standup = "---\nautonomator.schedule: \"0 9 * * *\"\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n"

func unreadable(t *testing.T, a *App, s fileStore) (readable func()) {
	t.Helper()
	readable = func() { _ = os.Chmod(s.folder(a.Layout), 0o700) }
	t.Cleanup(readable)
	if err := os.Chmod(s.folder(a.Layout), 0); err != nil {
		t.Fatal(err)
	}
	return readable
}

func TestANeedNotReadYetLetsNothingRunOrBeTrusted(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "bridge", "true\n", "true\n", true)
	trustedProgram(t, a, "backup", "needs: [bridge]\nschedule: \"0 9 * * *\"\neach-run: stands-alone\n", "true\n")
	trustedProgram(t, a, "report", "needs: [bridge]\n", "true\n")
	missedAt(t, a, "backup", time.Now().Add(-time.Hour))
	if err := a.change(&catchUpRequested{Name: "backup", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	a.graph.savedAtStop()

	readable := unreadable(t, a, Apps)
	g, ctx := a.reloaded(t).graph, t.Context()
	n, byHand := g.automation("backup"), g.automation("report")
	_, trusts := g.review(Hooks, "backup")
	runs := (&automationRun{g: g, n: byHand, def: byHand.runnable(), log: os.Stderr}).run(ctx)
	for asked, err := range map[string]error{"trusted": trusts, "run": runs} {
		if err == nil || !strings.Contains(err.Error(), "bridge isn't read yet") {
			t.Errorf("%s before the app it needs is read: %v", asked, err)
		}
	}
	if err := g.mayCatchUp(n.runnable()); err == nil || !strings.Contains(err.Error(), "catching up already") {
		t.Errorf("asked to catch up while it does: %v", err)
	}
	gap := n.toDo().items.Due()[0]
	readable()
	_ = g.settle(ctx)
	j := jobAsked(askingFor(n.name, gap))
	if _, admitted := (admission{n}).Admits(ctx, j); !admitted {
		t.Error("its catch-up isn't let through")
	}
	if err := n.carriesOut(ctx, j); err != nil {
		t.Errorf("its catch-up doesn't have the app it needs read, and go on: %v", err)
	}
	if _, err := g.review(Hooks, "backup"); err != nil || !n.assess().isOn() {
		t.Fatalf("once it's read, it runs: %v, and its review: %v", n.assess().isOn(), err)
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

	unreadable(t, a, Streams)
	unreadable(t, a, Apps)
	g, ctx := a.reloaded(t).graph, t.Context()
	for name, unread := range map[string]string{"on-mail": "", "needs-more": "the app bridge isn't read yet"} {
		n := g.automation(name)
		if err := g.needsTakenIn(n); err == nil {
			t.Fatalf("%s: everything is read, so this tests nothing", name)
		}
		if unmet := ok(asked(g.app).HookView(name))(t).Unmet; unread == "" && len(unmet) > 0 || unread != "" && (len(unmet) != 1 || unmet[0].String() != unread) {
			t.Errorf("%s: it won't run for %v, not %q", name, unmet, unread)
		}
		run := (&automationRun{g: g, n: n, def: n.runnable(), dryRun: true, log: os.Stderr}).run(ctx)
		_, catchesUp := (&catchUpAct{Name: name}).act(ctx, &daemon{live: g}, io.Discard)
		for asked, err := range map[string]error{"a run by hand": run, "a catch-up": catchesUp} {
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
	if _, err := ownOf(byCommand).Add(context.Background(), Hooks, "standup", from, false); err != nil {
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
		taken: func(g *graph) error { return g.tookIn(Hooks, "standup") },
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
	addOnEvents(t, from, "sorter", "program.yaml", "executable: ./act\nwrites: false\nneeds: [bridge]\ndatasets: [letters]\non: {stream: mail}\n", "true\n")
	addPlugin(t, from, "cal", "command: /bin/true\ndatasets: [letters]\n")
	writeFile(t, Datasets.file(from.Layout, "letters"), "version: 1\nfiles: {letter: {path: '*.json', keep: forever, schema: {type: object}}}\n")
	if err := os.CopyFS(filepath.Dir(to.Layout.Automations()), os.DirFS(filepath.Dir(from.Layout.Automations()))); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	for _, s := range stores {
		if err := os.CopyFS(s.folder(to.Layout), os.DirFS(s.folder(from.Layout))); err != nil && !os.IsExist(err) {
			t.Fatal(err)
		}
	}
	g, judged := to.graph, 0
	g.eachStatus(func(is *wholeStatus) {
		for _, r := range is.all.drawn().Rows {
			judged++
			for _, p := range r.Problems {
				if strings.Contains(p.Text, "isn't installed") || strings.Contains(p.Text, "isn't read yet") || strings.Contains(p.Text, "no stream") {
					t.Errorf("%s says %q", r.Name, p.Text)
				}
			}
		}
	})
	p := pipelineOf(t, to)
	if err := g.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.disp.Wait()
	if err := g.needsTakenIn(g.automation("sorter")); err != nil || judged == 0 {
		t.Fatalf("judged %d times: %v", judged, err)
	}
}

func TestAFolderThatCantBeReadKeepsWhatItHeldAndStopsNoCommand(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "bridge", "true\n", "true\n", true)
	trustedProgram(t, a, "backup", "needs: [bridge]\n", "true\n")
	readable := unreadable(t, a, Apps)

	from := filepath.Join(t.TempDir(), "standup.prompt")
	writeFile(t, from, standup)
	if _, err := ownOf(a).Add(t.Context(), Hooks, "standup", from, false); err != nil {
		t.Fatalf("a prompt can't be added: %v", err)
	}
	bridge := a.graph.externalApp("bridge")
	if ps := verdictNow(a.graph.dataFolder()).Problems; len(ps) != 1 || !hasFile(bridge) || !a.graph.automation("backup").assess().isOn() {
		t.Fatalf("the data folder says %v, the app is there: %v", ps, hasFile(bridge))
	}
	readable()
	if err := a.graph.settle(t.Context()); err != nil || len(verdictNow(a.graph.dataFolder()).Problems) != 0 {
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
	if _, err := ownOf(a).Add(t.Context(), Hooks, "standup", from, false); err == nil {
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
	if _, err := ownOf(a).Add(t.Context(), Hooks, "standup", from, false); err != nil || kept.enabled() {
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
		taken: func(g *graph) error { return g.tookIn(Hooks, "standup") },
	}); err != nil || !strings.Contains(a.graph.automation("standup").defined().Source(), "It done.") {
		t.Fatalf("done, with the old definition held: %v", err)
	}
	if err := a.writesConfig(unseen(config, "41", "42")); err != nil || a.Settings().Int("history.retention-days") != 42 {
		t.Fatalf("done, with the old config held: %v", err)
	}
	ended, end := context.WithCancel(t.Context())
	end()
	a.graph.writer.onceWritten(func(context.Context, []change) func(context.Context) error {
		return func(ctx context.Context) error { return ctx.Err() }
	})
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
	g.eachStatus(func(*wholeStatus) {
		shown++
		for n := range all[*automation](g) {
			if _, there := n.toTakeIn(); there && n.name != "torn" {
				t.Errorf("shown with %s still to be taken in", n.name)
			}
		}
	})
	p := pipelineOf(t, a)
	p.disp.Wait()
	for what, change := range map[string]func(){
		"one broken":      func() { writeFile(t, automations.PromptPath(dir, "standup"), "---\ntools: [\n---\nGo.\n") },
		"several dropped": func() { write("one", "two", "three") },
		"some gone, one new": func() {
			if err := errors.Join(os.RemoveAll(automations.PromptPath(dir, "one")), os.RemoveAll(automations.PromptPath(dir, "two"))); err != nil {
				t.Fatal(err)
			}
			write("four")
		},
	} {
		change()
		shown = 0
		if err := g.run(t.Context(), g.dataFolder().looker); err != nil {
			t.Fatal(err)
		}
		if p.disp.Wait(); shown == 0 {
			t.Errorf("%s: never shown", what)
		}
	}
}

func TestAChangedFileTriggersOnlyItsOwnThing(t *testing.T) {
	a := testApp(t)
	g := a.graph
	begun(t, newPipeline(t.Context(), a))
	for _, name := range []string{"one", "two", "three"} {
		writeFile(t, automations.PromptPath(a.Layout.Automations(), name), standup)
	}
	told(t, a)
	triggered := func() (names []string) {
		told := &g.theApp().told
		for _, j := range given(slices.Concat(told.hearing(g.dataFolder().Key()), told.hearing(anyPart)), changed(g.dataFolder().Key())) {
			names = append(names, j.Hook())
		}
		return names
	}
	if names := triggered(); len(names) != 0 {
		t.Fatalf("triggered with nothing to take in: %q", names)
	}
	writeFile(t, automations.PromptPath(a.Layout.Automations(), "two"), standup+"More.\n")
	g.withNothingFollowing(func() { _ = g.run(t.Context(), g.dataFolder().looker) })
	if names := triggered(); !slices.Equal(names, []string{"take in the file of automation two"}) {
		t.Fatalf("triggered: %q", names)
	}
}

func TestWhatOnlyADeletedAutomationsRunNeededGoesAsTheRunEnds(t *testing.T) {
	a := testApp(t)
	path := trustedProgram(t, a, "backup", "needs: [ghost]\n", "true\n").Path()
	g, n := a.graph, a.graph.automation("backup")
	run := history.Entry{Run: runstatus.Run{ID: "backup/2026-01-01T000000Z", Hook: "backup", StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}}
	going := run
	going.Outcome = runstatus.OutcomeRunning
	n.notes(going, n.definition.Load())
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	if !g.has("app:ghost") {
		t.Fatal("what the run needs went as it ran")
	}
	var heard []string
	g.afterEachChange(func(changed []string, _ bool) {
		heard = append(heard, changed...)
	})
	if err := g.writer.apply(&ranEnded{Entry: run}); err != nil || !slices.Contains(heard, n.Key()) {
		t.Fatalf("its end told %q: %v", heard, err)
	}
	hearsWhatRan(a, "backup")
	if err := g.settle(t.Context()); err != nil || g.has("app:ghost") {
		t.Fatalf("what only it needed is still there: %v", err)
	}
}

func TestConvertingWhatWasLeftLeavesNothingToRunLater(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	needsTheGraph := slices.IndexFunc(migrations, func(m migration) bool { return reflect.ValueOf(m).Pointer() == reflect.ValueOf(oneStateFile).Pointer() })
	if err := errors.Join(atomicfile.WriteJSON(a.Layout.MigrationLeft(), map[int][]string{needsTheGraph: {"left"}}),
		atomicfile.WriteJSON(a.Layout.formerTrust(), map[string]any{"routines": map[string]any{}})); err != nil {
		t.Fatal(err)
	}
	unreadable(t, a, Hooks)
	toRunLater := func() int {
		var is strings.Builder
		if err := pprof.Lookup("goroutine").WriteTo(&is, 2); err != nil {
			t.Fatal(err)
		}
		return strings.Count(is.String(), "created by github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch.(*Dispatcher).later")
	}
	was := toRunLater()
	NewApp(a.Layout, a.Plugins.Secrets).convertsWhatWasLeft()
	if exists(a.Layout.MigrationLeft()) || exists(a.Layout.formerTrust()) {
		t.Fatal("it wasn't converted, so this tests nothing")
	}
	if is := toRunLater(); is != was {
		t.Fatalf("%d hooks of the graph it was converted with still run later", is-was)
	}
}
