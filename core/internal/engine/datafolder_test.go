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
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAHistoryThatCantBeSavedSaysSoOnceUntilItCan(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "p", "autonomator.schedule: \"0 * * * *\"\nautonomator.outcome: {done: It went., nothingToDo: []}\n")
	folder := filepath.Join(a.Layout.History(), "p")
	must(t, os.MkdirAll(folder, 0o700))
	its := loaded(a).automation("p").history()
	ran := func() error {
		now := time.Now()
		return ends(a, history.Entry{Run: runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSuccess}}, "p")
	}
	must(t, os.Chmod(folder, 0o500))
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	for range 2 {
		if ran() == nil {
			t.Fatal("a line that can't be written says nothing")
		}
	}
	must(t, decidedNow(a, its, its.looksWhetherItCanBeSaved))
	const says = "the run history of p can't be saved"
	s := judgedStatus(t, a, time.Now())
	if notices := reporters.Told(s, reporters.Memory{}); problemSaying(s.Row("p").Problems, says) == nil || len(notices) != 1 || !strings.HasPrefix(notices[0].Title, says) {
		t.Fatalf("its row says %+v, and I'm told %+v", s.Row("p").Problems, notices)
	}
	must(t, os.Chmod(folder, 0o700))
	must(t, decidedNow(a, its, its.looksWhetherItCanBeSaved))
	if left := ok(os.ReadDir(folder))(t); its.cantBeSaved() || len(left) > 0 {
		t.Fatalf("it can be saved again, and trying it left %v", left)
	}
}

func TestWhatARunCostIsCountedOnceThoughItsEndCantBeSaved(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "p", "")
	answers, asked := make(chan struct{}), make(chan struct{})
	useModel(t, a, &fakeModel{gate: answers, started: asked, costs: 2})
	listen(t, a)
	n, folder := a.graph.automation("p"), filepath.Join(a.Layout.History(), "p")
	done := make(chan error, 1)
	go func() { done <- listening{t, a}.runs("p") }()
	<-asked
	must(t, os.Chmod(folder, 0o500))
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	close(answers)
	must(t, <-done)
	spent := func() int { return len(a.graph.spending().kept()) }
	waitUntil(t, "its cost is counted", func() bool { return n.history().cantBeSaved() && spent() == 1 })
	must(t, os.Chmod(folder, 0o700))
	must(t, decidedNow(a, n.history(), n.history().looksWhetherItCanBeSaved))
	waitUntil(t, "its end is saved", func() bool { return !has(n, runstatus.OutcomeSuccess) && n.lastRun().Ended() })
	if spent() != 1 {
		t.Fatalf("once written down: %+v", a.graph.spending().kept())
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
