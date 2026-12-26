//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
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

func TestARunNamesItsAutomationOnlyWhenWhatCantBeSavedChanges(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "p", "autonomator.schedule: \"0 * * * *\"\nautonomator.outcome: {done: It went., nothingToDo: []}\n")
	folder := filepath.Join(a.Layout.History(), "p")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	var woken [][]string
	a.graph.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		woken = append(woken, changed)
		return nil
	}, nil)
	ran := func() {
		now := time.Now()
		if err := a.graph.loop.apply(&ranRun{Name: "p", Entry: history.Entry{Run: runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSuccess}}}); err != nil {
			t.Fatal(err)
		}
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
	ran()
	key := a.graph.automation("p").Key()
	if want := [][]string{{key}, nil, {key}, nil}; !reflect.DeepEqual(woken, want) {
		t.Fatalf("woken: %q, want %q", woken, want)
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
		if err := g.loop.submit(&reporting, Changes{Notifications: []Notification{{Notification: notifications.Notification{Source: notifications.SourceRun, Title: title}}}}); err != nil {
			t.Fatalf("telling %s: %v", title, err)
		}
	}
	unsaved := func() bool {
		return slices.ContainsFunc(g.notifyTool().Verdict().Problems, func(p problem.Problem) bool {
			return strings.HasPrefix(p.What.String(), "notifications can't be saved")
		})
	}
	tell("lost at a restart")
	if !unsaved() || len(g.notifyTool().notices().Kept()) != 1 {
		t.Fatalf("a notification that can't be saved: problems %v, kept %d", g.notifyTool().Verdict().Problems, len(g.notifyTool().notices().Kept()))
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	tell("saved")
	if unsaved() {
		t.Fatal("the tool still says notifications can't be saved")
	}
}
