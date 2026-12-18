package engine

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func TestAnAutomationMissingFromOneLoadKeepsItsTrustAndRuns(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	at := time.Now()
	recordRan(t, a, "standup", runstatus.Run{ID: "r1", StartedAt: at, FinishedAt: &at, Outcome: runstatus.OutcomeSuccess})
	aside := x.Path() + ".aside"
	if err := os.Rename(x.Path(), aside); err != nil {
		t.Fatal(err)
	}
	a.Reread()
	a.LoadInstallations()
	if err := a.change(&notificationsPruned{At: at}); err != nil {
		t.Fatal(err)
	}
	restarted(a)
	if err := os.Rename(aside, x.Path()); err != nil {
		t.Fatal(err)
	}
	a.Reread()
	a.LoadInstallations()
	if why, err := a.Untrusted(x); !why.IsZero() || err != nil {
		t.Fatalf("its trust was lost: %v %v", why, err)
	}
	if run := lastRunOf(a, "standup"); run == nil || run.ID != "r1" {
		t.Fatalf("its runs were lost: %+v", run)
	}
	if _, err := a.Delete(store.Writers(), Hooks, "standup"); err != nil {
		t.Fatal(err)
	}
	x = writeUntrusted(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	if why, _ := a.Untrusted(x); why.IsZero() || lastRunOf(a, "standup") != nil {
		t.Fatal("a deleted automation's trust or runs came back with one of its name")
	}
}

func TestAStateFileThatCantBeReadIsSetAsideNotWrittenOver(t *testing.T) {
	for name, damaged := range map[string]string{
		"the whole file": "{\"core\": ",
		"one entry":      `{"automation:standup": {"runs": 5}}`,
	} {
		t.Run(name, func(t *testing.T) {
			a := testApp(t)
			writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
			writeFile(t, a.Layout.State(), damaged)
			restarted(a)
			a.LoadInstallations()
			if err := a.change(&notificationsPruned{At: time.Now()}); err != nil {
				t.Fatal(err)
			}
			kept, _ := filepath.Glob(filepath.Join(a.Layout.Data(), "state.unreadable-*.json"))
			if len(kept) != 1 || string(ok(os.ReadFile(kept[0]))(t)) != damaged {
				t.Fatalf("the damaged file wasn't kept as it was: %v", kept)
			}
			if string(ok(os.ReadFile(a.Layout.State()))(t)) == damaged {
				t.Fatal("state.json is still the damaged file")
			}
			if saying := folderProblem(t, a, "state.json"); saying == nil || !strings.Contains(saying.Text, kept[0]) {
				t.Fatalf("the app doesn't say state.json couldn't be read: %+v", saying)
			}
			if err := os.Remove(kept[0]); err != nil {
				t.Fatal(err)
			}
			if saying := folderProblem(t, a, "state.json"); saying != nil {
				t.Fatalf("still said once the copy is deleted: %+v", saying)
			}
		})
	}
}

func TestStateThatCantBeSavedIsAProblemOnTheApp(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't write to")
	}
	a := testApp(t)
	if err := os.Chmod(a.Layout.Data(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(a.Layout.Data(), 0o700) })
	if _, err := a.addRunNotification("nightly", "routines", "r-1", pluginapi.Notice{Title: "unsaved"}, time.Now); err == nil {
		t.Fatal("a change that couldn't be saved said nothing")
	}
	if problemSaying(judgedStatus(t, a, time.Now()).Reasons, "can't be saved to state.json") == nil {
		t.Fatal("a failing save isn't a problem")
	}
	if err := os.Chmod(a.Layout.Data(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := a.addRunNotification("nightly", "routines", "r-2", pluginapi.Notice{Title: "saved"}, time.Now); err != nil {
		t.Fatal(err)
	}
	if problemSaying(judgedStatus(t, a, time.Now()).Reasons, "can't be saved") != nil {
		t.Fatal("still a problem once saved")
	}
}

func folderProblem(t *testing.T, a *App, text string) *runstatus.Reason {
	t.Helper()
	if err := readDataFolder(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	return problemSaying(judgedStatus(t, a, time.Now()).Reasons, text)
}
