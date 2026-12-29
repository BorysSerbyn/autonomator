//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAHistoryThatCantBeSavedSaysSoOnceAndWritesItAllDownWhenItCan(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "p", "autonomator.schedule: \"0 * * * *\"\nautonomator.outcome: {done: It went., nothingToDo: []}\n")
	folder := filepath.Join(a.Layout.History(), "p")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	its := loaded(a).automation("p").history()
	ran := func() {
		now := time.Now()
		if err := a.graph.writer.apply(&ranRun{Name: "p", Entry: history.Entry{Run: runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSuccess}}}); err != nil {
			t.Fatal(err)
		}
		_ = decidedNow(a, its, its.writesDown)
	}
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	ran()
	ran()
	const says = "the run history of p can't be saved"
	s := judgedStatus(t, a, time.Now())
	if notices := reporters.Told(s, reporters.Memory{}); problemSaying(s.Row("p").Problems, says) == nil || len(notices) != 1 || !strings.HasPrefix(notices[0].Title, says) {
		t.Fatalf("its row says %+v, and I'm told %+v", s.Row("p").Problems, notices)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	ran()
	if runs := ok(its.runs.Listed())(t); len(runs) != 3 || its.cantBeSaved() {
		t.Fatalf("written down once it can be: %+v", runs)
	}
}

func TestWhatARunCostIsCountedOnceThoughItsHistoryCantBeSaved(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "p", "")
	listen(t, a)
	its, now, folder := a.graph.automation("p").history(), time.Now(), filepath.Join(a.Layout.History(), "p")
	must(t, os.MkdirAll(filepath.Dir(folder), 0o700))
	must(t, os.WriteFile(folder, nil, 0o600))
	for i := range 2 {
		at := now.Add(time.Duration(i) * time.Second)
		must(t, a.graph.writer.applyAndAwait(t.Context(), &ranEnded{history.Entry{Run: runstatus.Run{Hook: "p", StartedAt: at, FinishedAt: &at, Outcome: runstatus.OutcomeSuccess}, Result: &llm.Result{Backend: "api", CostUSD: 2}}}))
		if spent := a.graph.backend().spending(); !its.cantBeSaved() || len(spent) != i+1 {
			t.Fatalf("after run %d: %+v", i+1, spent)
		}
	}
	must(t, os.Remove(folder))
	must(t, a.graph.writer.applyAndAwait(t.Context(), &changeOf[*runHistory]{its, ok(its.writesDown(t.Context(), a, func(time.Duration) {}))(t)}))
	if spent := a.graph.backend().spending(); its.cantBeSaved() || len(spent) != 2 {
		t.Fatalf("once written down: %+v", spent)
	}
}

func TestANotificationThatCantBeSavedIsShownAndItsToolSaysSoUntilOneIs(t *testing.T) {
	g := loaded(testApp(t))
	dir := g.app.Layout.Notices()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	tell := func(title string) {
		t.Helper()
		if err := g.writer.apply(Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceRun, Title: title}}}); err != nil {
			t.Fatalf("telling %s: %v", title, err)
		}
	}
	unsaved := func() bool {
		return slices.ContainsFunc(verdictNow(g.notifyTool()).Problems, func(p problem.Problem) bool {
			return strings.HasPrefix(p.What.String(), "notifications can't be saved")
		})
	}
	tell("lost at a restart")
	if !unsaved() || len(g.notifyTool().notices().Kept()) != 1 {
		t.Fatalf("a notification that can't be saved: problems %v, kept %d", verdictNow(g.notifyTool()).Problems, len(g.notifyTool().notices().Kept()))
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	tell("saved")
	if unsaved() {
		t.Fatal("the tool still says notifications can't be saved")
	}
}
