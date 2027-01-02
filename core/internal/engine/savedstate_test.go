package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAnAutomationMissingFromOneLoadKeepsItsTrustAndRuns(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	at := time.Now()
	recordRan(t, a, "standup", runstatus.Run{StartedAt: at, FinishedAt: &at, Outcome: runstatus.OutcomeSuccess})
	aside := x.Path() + ".aside"
	if err := os.Rename(x.Path(), aside); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	a.LoadInstallations()
	restarted(a)
	if err := os.Rename(aside, x.Path()); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	a.LoadInstallations()
	if why, err := asked(a).Untrusted(x.Store(), x.Name()); !why.IsZero() || err != nil {
		t.Fatalf("its trust was lost: %v %v", why, err)
	}
	if run := lastRunOf(a, "standup"); run == nil || !run.StartedAt.Equal(at) {
		t.Fatalf("its runs were lost: %+v", run)
	}
	if _, err := asked(a).Delete(Hooks, "standup"); err != nil {
		t.Fatal(err)
	}
	x = writeUntrusted(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	if why, _ := asked(a).Untrusted(x.Store(), x.Name()); why.IsZero() {
		t.Fatal("a deleted automation's trust came back with one of its name")
	}
}

func TestWhatsKeptOfAThingGoesOnceItsFileIsLongGone(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	setEnabled(t, a, "standup", false)
	src := ok(os.ReadFile(x.Path()))(t)
	gone := func(days int) {
		t.Helper()
		if err := os.Remove(x.Path()); err != nil {
			t.Fatal(err)
		}
		told(t, a)
		restarted(a)
		at := time.Now().AddDate(0, 0, -days)
		sets(a.graph, func(w looper.Write) { a.graph.automation("standup").fileGone.Store(w, &at) })
		if err := ranNamed(a, "forget automation standup once it's long gone"); err != nil {
			t.Fatal(err)
		}
		a.graph.savedAtStop()
	}
	back := func() *automation {
		t.Helper()
		writeFile(t, x.Path(), string(src))
		told(t, a)
		return a.graph.automation("standup")
	}
	gone(89)
	if n := back(); n.enabled() || n.trusted.Load() == nil {
		t.Fatalf("back before its history went: enabled %v, trusted %v", n.enabled(), n.trusted.Load())
	}
	gone(91)
	if exists(a.Layout.StateOf("automation:standup")) {
		t.Fatal("its state file stayed")
	}
	if n := back(); n.enabled() || n.trusted.Load() != nil {
		t.Fatalf("one of its name, much later: enabled %v, trusted %v", n.enabled(), n.trusted.Load())
	}
}

func TestAStateFileThatCantBeReadIsSetAsideNotWrittenOver(t *testing.T) {
	const path = "state/automations/standup.json"
	for _, damaged := range []string{`{"trust": `, `{"trust": 5}`} {
		t.Run(damaged, func(t *testing.T) {
			a := testApp(t)
			file := a.Layout.in(filepath.FromSlash(path))
			writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
			writeFile(t, file, damaged)
			restarted(a)
			a.LoadInstallations()
			ticked(t, a, "standup", time.Now())
			kept, _ := filepath.Glob(filepath.Join(a.Layout.Data(), "*.unreadable-*.json"))
			if len(kept) != 1 || string(ok(os.ReadFile(kept[0]))(t)) != damaged {
				t.Fatalf("the damaged file wasn't kept as it was: %v", kept)
			}
			if raw, _ := os.ReadFile(file); string(raw) == damaged {
				t.Fatal("it's still the damaged file")
			}
			if saying := folderProblem(t, a, path); saying == nil || !strings.Contains(saying.Text, kept[0]) {
				t.Fatalf("the app doesn't say it couldn't be read: %+v", saying)
			}
			if err := os.Remove(kept[0]); err != nil {
				t.Fatal(err)
			}
			if saying := folderProblem(t, a, path); saying != nil {
				t.Fatalf("still said once the copy is deleted: %+v", saying)
			}
		})
	}
}

func TestStateThatCantBeSavedIsAProblemOfItsThing(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	if err := os.RemoveAll(a.Layout.State()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, a.Layout.State(), "in the way")
	saying := func() *runstatus.Reason {
		t.Helper()
		_ = ranNamed(a, "keep the state file of automation standup")
		return problemSaying(judgedStatus(t, a, time.Now()).Reaching(), "can't keep the state file of automation standup")
	}
	first, again := saying(), saying()
	if first == nil || again == nil || first.Node != "automation:standup" || first.Health != runstatus.HealthError {
		t.Fatalf("a failing save isn't its automation's problem: %+v, %+v", first, again)
	}
	if first.Text != again.Text {
		t.Fatalf("each failing save says something new, so the status changes with every save: %q, %q", first.Text, again.Text)
	}
	if err := os.Remove(a.Layout.State()); err != nil {
		t.Fatal(err)
	}
	must(t, a.graph.does(t.Context(), askedOf(thing(a.graph.automation("standup")), isNeededNow)))
	if saying() != nil || !exists(a.Layout.StateOf("automation:standup")) {
		t.Fatal("still a problem once saved")
	}
}

func folderProblem(t *testing.T, a *App, text string) *runstatus.Reason {
	t.Helper()
	if err := sensedNow(a, a.graph.dataFolder(), a.graph.dataFolder().readDataFolder); err != nil {
		t.Fatal(err)
	}
	return problemSaying(judgedStatus(t, a, time.Now()).Reaching(), text)
}
