//go:build unix

package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
)

func swapExecutable(t *testing.T, a *App, name, body string) {
	t.Helper()
	dir := filepath.Dir(automations.Path(a.Layout.Automations(), name))
	writeExe(t, dir, ".prog", body)
	if err := os.Rename(filepath.Join(dir, ".prog"), filepath.Join(dir, "prog")); err != nil {
		t.Fatal(err)
	}
}

func TestARunKeepsTheVersionItStartedWithAndOneWaitingRunsTheEdit(t *testing.T) {
	for name, trusted := range map[string]bool{"trusted": true, "not trusted": false} {
		t.Run(name, func(t *testing.T) {
			a := testApp(t)
			photosApp(t, a)
			said := filepath.Join(t.TempDir(), "said")
			gate := filepath.Join(t.TempDir(), "go")
			trustedProgram(t, a, "backup", "holds: [photos]\n", "touch '"+gate+".at'\n"+untilExists(gate)+"echo old >> '"+said+"'\n")
			trustedProgram(t, a, "albums", "needs: [photos]\n", "echo old >> '"+said+"'\n")
			startDaemon(t, a, "backup")
			going := byDaemon(a, "backup", false)
			eventually(t, "backup never started", func() bool { return exists(gate + ".at") })
			waiting := byDaemon(a, "albums", false)
			eventually(t, "albums never waited", func() bool {
				r := lastRunOf(a, "albums")
				return r != nil && r.Outcome == runstatus.OutcomeQueued
			})

			for _, name := range []string{"backup", "albums"} {
				swapExecutable(t, a, name, "echo new >> '"+said+"'\n")
				told(t, a)
				if trusted {
					if err := a.TrustNow(name); err != nil {
						t.Fatal(err)
					}
				}
			}
			touch(t, gate)
			finished(t, going)
			err := <-waiting
			out, _ := os.ReadFile(said)
			if trusted && (err != nil || string(out) != "old\nnew\n") {
				t.Fatalf("they ran %q: %v", out, err)
			}
			if r := lastRunOf(a, "albums"); !trusted && (err == nil || !strings.Contains(err.Error(), "changed since you trusted it") || string(out) != "old\n" || r != nil) {
				t.Fatalf("not trusted, they ran %q: %v, %+v", out, err, r)
			}
		})
	}
}

func TestAnExecutableSwappedUnseenIsntRun(t *testing.T) {
	a := testApp(t)
	ran := filepath.Join(t.TempDir(), "ran")
	trustedProgram(t, a, "backup", "", "true\n")
	swapExecutable(t, a, "backup", "touch '"+ran+"'\n")
	n := a.graph.automation("backup")
	r := &automationRun{g: a.graph, n: n, def: n.runnable(), log: os.Stderr}
	if _, err := runProgram(context.Background(), a, r.context()); err == nil || !strings.Contains(err.Error(), "isn't the one you trusted") || exists(ran) {
		t.Fatalf("ran %v: %v", exists(ran), err)
	}

	FakeSleep(t)
	itself := `printf '#!/bin/sh\ntouch %s\n' '` + ran + `' > "$0.new"; chmod +x "$0.new"; mv "$0.new" "$0"; exit 1` + "\n"
	trustedProgram(t, a, "sync", "", itself)
	n = a.graph.automation("sync")
	r = &automationRun{g: a.graph, n: n, def: n.runnable(), log: os.Stderr}
	if _, err := runProgram(context.Background(), a, r.context()); err == nil || !strings.Contains(err.Error(), "isn't the one you trusted") || exists(ran) {
		t.Fatalf("run again after sleep, it ran %v: %v", exists(ran), err)
	}
}

func TestWhatDoesntLoadKeepsItsTrustAndRunsOnceItDoes(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	startDaemon(t, a, "backup")
	path := automations.Path(a.Layout.Automations(), "backup")
	was, _ := os.ReadFile(path)
	runs := func(what string, want bool, why string) {
		t.Helper()
		told(t, a)
		_, err := NewClient(a.Layout).RunByDaemon(context.Background(), RunAsked{Name: "backup"}, os.Stderr)
		if (err == nil) != want || err != nil && !strings.Contains(err.Error(), why) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	writeFile(t, path, "executable: [\n")
	runs("broken", false, "")
	writeFile(t, path, string(was))
	runs("mended", true, "")

	src := t.TempDir()
	writeExe(t, src, "watch", "true\n")
	writeFile(t, filepath.Join(src, streams.File), "executable: ./watch\nmode: live\n")
	if err := writeStream(a, "backup", filepath.Join(src, streams.File)); err != nil {
		t.Fatal(err)
	}
	runs("with a stream of its name", false, `a stream named "backup" already exists`)
	if broken := ok(asked(a).ListStreams(runstatus.Whose{}))(t).Broken; len(broken) != 1 || !strings.Contains(broken[0].Why.String(), `a routine named "backup" already exists`) {
		t.Fatalf("the stream loads: %+v", broken)
	}
	if err := os.RemoveAll(filepath.Join(a.Layout.Streams(), "backup")); err != nil {
		t.Fatal(err)
	}
	runs("alone again", true, "")
}

func TestAChangedSettingShowsAtOnce(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	if _, err := asked(a).SetSetting("automations.backup.timeout", "7m"); err != nil {
		t.Fatal(err)
	}
	if v := ok(asked(a).HookView("backup"))(t); v.Timeout != "7m" || !v.Trusted {
		t.Fatalf("%q, trusted %v", v.Timeout, v.Trusted)
	}
}

func TestARunWhoseFileIsDeletedKeepsItsRowUntilItsEndIsRecorded(t *testing.T) {
	a := testApp(t)
	gate := filepath.Join(t.TempDir(), "go")
	trustedProgram(t, a, "backup", "", "touch '"+gate+".at'\n"+untilExists(gate))
	startDaemon(t, a, "backup")
	row := func() (HookFacts, bool) {
		rows := ok(asked(a).ListHooks(runstatus.Whose{}))(t).Rows
		if len(rows) == 0 {
			return HookFacts{}, false
		}
		return *rows[0], true
	}
	going := byDaemon(a, "backup", false)
	eventually(t, "it never started", func() bool { return exists(gate + ".at") })
	if v, _ := row(); !v.Running || v.LastRun.Reason != "" {
		t.Fatalf("as it runs what the file says: %+v", v.LastRun)
	}
	setEnabled(t, a, "backup", false)
	if v, _ := row(); v.LastRun.Reason != "" || v.Enabled {
		t.Fatalf("a pause counts as an edit: %+v", v.LastRun)
	}
	setEnabled(t, a, "backup", true)
	changeSetting(t, a, "automations.backup.timeout", "7m")
	if v, _ := row(); v.LastRun.Reason != "on the version before your edit" || !strings.HasSuffix(v.Node.Says.String(), ", on the version before your edit") {
		t.Fatalf("after an edit: %+v, %q", v.LastRun, v.Node.Says)
	}

	if err := os.RemoveAll(filepath.Dir(automations.Path(a.Layout.Automations(), "backup"))); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	v, shown := row()
	if !shown || v.LastRun.Reason != "though its file is deleted" || v.Actions.Has("run") || !v.Actions.Has("stop") || len(v.Problems) != 0 {
		t.Fatalf("deleted as it ran: %v, %+v %+v", shown, v.LastRun, v.Actions)
	}
	if _, err := NewClient(a.Layout).RunByDaemon(context.Background(), RunAsked{Name: "backup"}, os.Stderr); err == nil {
		t.Fatal("it ran again, with no file")
	}
	touch(t, gate)
	finished(t, going)
	if v, shown := row(); shown {
		t.Fatalf("its row stayed: %+v", v)
	}
	runs := ok(a.runsOf("backup"))(t).Kept()
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeSuccess || runs[0].Reason != "" {
		t.Fatalf("its run's end: %+v", runs)
	}
}

func TestAskingForAThingJustEditedTakesTheEdit(t *testing.T) {
	a := testApp(t)
	said := filepath.Join(t.TempDir(), "said")
	trustedProgram(t, a, "backup", "", "echo old >> '"+said+"'\n")
	startDaemon(t, a, "backup")

	swapExecutable(t, a, "backup", "echo new >> '"+said+"'\n")
	if err := <-byDaemon(a, "backup", false); err == nil || !strings.Contains(err.Error(), "changed since you trusted it") {
		t.Fatalf("a run asked for right after an edit: %v", err)
	}
	swapExecutable(t, a, "backup", "echo newer >> '"+said+"'\n")
	r, err := asked(a).ReviewTrust(Hooks, "backup")
	if err != nil || r.Trusted {
		t.Fatalf("reviewed %+v: %v", r, err)
	}
	if _, err := asked(a).ApplyTrust(Hooks, "backup", r, OnlyTrust); err != nil {
		t.Fatal(err)
	}
	finished(t, byDaemon(a, "backup", false))
	if out, _ := os.ReadFile(said); string(out) != "newer\n" {
		t.Fatalf("it ran %q", out)
	}
}

func TestARunRefusedForItsSettingsSaysSo(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	saveAlso(t, a, "backup", "settings", `{"timeout": "soon"}`)
	a = a.reloaded(t)
	startDaemon(t, a, "backup")
	if _, err := NewClient(a.Layout).RunByDaemon(context.Background(), RunAsked{Name: "backup"}, os.Stderr); err == nil || !strings.Contains(err.Error(), "automations.backup.timeout") {
		t.Fatalf("refused: %v", err)
	}
}

func TestAnInstallRecordedByAnEarlierVersionStillCountsAsUnedited(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nevents: {tick: It ticks}\n", "true\n")
	writePrompt(t, a, "brief", "")
	for _, name := range []string{"backup", "cal", "brief"} {
		if is, was := ok(a.installedHash(ok(a.graph.owner(name))(t).Key()))(t), ok(a.Layout.hashOnDisk(name))(t); is != was {
			t.Errorf("%s: %s, recorded as %s", name, is, was)
		}
	}
}

func TestAThingAddedByHandTakesItselfInAndKeepsItsState(t *testing.T) {
	a := testApp(t)
	p := pipelineOf(t, a)
	path := automations.PromptPath(a.Layout.Automations(), "standup")
	edited := func(schedule string) {
		t.Helper()
		writeFile(t, path, "---\nautonomator.schedule: \""+schedule+"\"\n---\nGo.")
		p.heard(watchingMyFiles, []occurrence.Observed{{ID: schedule, Type: "files.changed", At: time.Now(), Data: map[string]any{"paths": []any{path}}}})
		waitUntil(t, "its file to be taken in", func() bool {
			n := a.graph.automation("standup")
			return n != nil && n.runnable() != nil && string(n.runnable().Config.Schedule) == schedule
		})
	}
	edited("0 9 * * *")
	setEnabled(t, a, "standup", false)
	waitUntil(t, "its state to be kept", func() bool { return exists(a.Layout.StateOf("automation:standup")) })
	edited("0 10 * * *")
	if _, err := asked(a).Delete(Hooks, "standup"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "its state to go with it", func() bool { return !exists(a.Layout.StateOf("automation:standup")) })
	addOnEvents(t, a, "agenda", "program.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\n", "true\n")
	a.graph.savedAtStop()
	if exists(a.Layout.StateOf("stream:cal")) {
		t.Fatal("a stream never installed has a state file")
	}
}

func TestEveryFileOfABigDropIsTakenInWhileTheDataFolderIsBusy(t *testing.T) {
	a := testApp(t)
	busy, free := make(chan struct{}), make(chan struct{})
	looker := a.graph.dataFolder().looker
	var blocks atomic.Bool
	p := newPipeline(t.Context(), a)
	t.Cleanup(p.stop)
	p.sequencer.Stands = func(h sequencer.Hook) bool {
		if h == looker && blocks.CompareAndSwap(true, false) {
			close(busy)
			<-free
		}
		return a.graph.stands(h)
	}
	begun(t, p)
	p.sequencer.Going.Wait()
	blocks.Store(true)
	lines, printed := io.Pipe()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _ = printed.CloseWithError(watchMyFiles(a.Layout)(ctx, "", printed)) }()
	heardLast := make(chan struct{})
	go func() {
		for in := bufio.NewScanner(lines); in.Scan(); {
			ev, _, err := streams.ParseLine(in.Bytes(), time.Now())
			if err != nil {
				t.Error(err)
				return
			}
			p.heard(watchingMyFiles, []occurrence.Observed{*ev})
			if strings.Contains(in.Text(), "last.prompt") {
				close(heardLast)
				return
			}
		}
	}()
	<-busy
	const dropped = occurrence.MaxBatch + 50
	for i := range dropped {
		writeFile(t, automations.PromptPath(a.Layout.Automations(), fmt.Sprintf("dropped-%d", i)), "Go.")
	}
	time.Sleep(3 * watch.Every)
	writeFile(t, automations.PromptPath(a.Layout.Automations(), "last"), "Go.")
	<-heardLast
	close(free)
	waitUntil(t, "every file to be taken in", func() bool { return len(slices.Collect(installed[*automation](a.graph))) == dropped+1 })
}

type answersLate struct {
	fileStore
	once <-chan struct{}
}

func (s answersLate) names(l Layout) ([]string, error) {
	<-s.once
	return s.fileStore.names(l)
}

func TestACommandWaitsNoLongerThanItWantsForADataFolderThatDoesntAnswer(t *testing.T) {
	a := testApp(t)
	p := pipelineOf(t, a)
	p.sequencer.Going.Wait()
	was, answers := fileStores, make(chan struct{})
	fileStores = append([]fileStore{answersLate{was[0], answers}}, was[1:]...)
	ctx, enough := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer enough()
	settled := make(chan error, 1)
	go func() { settled <- a.graph.settle(ctx) }()
	select {
	case err := <-settled:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("it's told %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it still waits")
		defer func() { t.Log(<-settled) }()
	}
	close(answers)
	p.sequencer.Going.Wait()
	fileStores = was
}
