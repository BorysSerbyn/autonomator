//go:build unix

package engine

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestWhateverIsRedBelowAnAutomationStopsItsRunsAndIsToldOnce(t *testing.T) {
	w, _ := promptsOnABackend(t, "brief")
	addStream(t, w.a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, w.a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\n", "true\n")
	addOnEvents(t, w.a, "notes", "hook.yaml", recordingHook, "true\n")
	setEnabled(t, w.a, "backup", true)
	setEnabled(t, w.a, "notes", true)
	w.ran("brief")
	w.ran("backup")
	w.says(nil)

	writeFile(t, w.a.Layout.Config(), "runs: [\n")
	worked(t, w.a.graph.settle(t.Context()))
	w.says(map[string]runstatus.Health{"brief": red, "backup": red})
	w.stopped("brief", "config", runstatus.OutcomeFailed)
	w.stopped("backup", "config", runstatus.OutcomeFailed)
	w.says(nil, statusNow(w.a.graph.config()).Red().What.String())
	writeFile(t, w.a.Layout.Config(), "settings:\n  automations.backup.timeout: 5m\nmcpServers: {}\n")
	worked(t, w.a.graph.settle(t.Context()))
	w.ran("brief")
	w.ran("backup")
	w.says(map[string]runstatus.Health{"brief": runstatus.HealthAttention, "backup": runstatus.HealthAttention}, "config recovered")

	worked(t, known(w.a.graph, newStream("cal")).log().Failed("it can't connect", time.Now()))
	notes := w.a.graph.automation("notes")
	var unmet unmetError
	if err := notes.canStart(t.Context(), notes.runnable(), notes.actionNeeds(notes.runnable())); !errors.As(err, &unmet) || unmet.stoppedBy.Key() != "stream:cal" {
		t.Fatalf("its stream is failing: %v", err)
	}
	w.ran("brief")
}

func TestARunAsksAgainWhatIsRedBelowItBeforeItGivesUp(t *testing.T) {
	url, _ := calServer(t)
	w, cal := promptsOnCal(t, "url: "+url+"\nauth: none\n", "agenda")
	w.checks(cal)
	is := *cal.reach.Load()
	is.unreachable = "it was down"
	worked(t, w.a.change(&changeOf[*Plugin]{cal, func(p *Plugin) error { return p.reach.holds(is) }}))
	if p := statusNow(cal).Red(); p == nil || !strings.Contains(p.What.String(), "can't be reached") {
		t.Fatalf("down: %+v", p)
	}
	w.ran("agenda")
}

func TestItsOwnFailureDoesntKeepAnAutomationFromRunning(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\n", "exit 1\n")
	setEnabled(t, a, "backup", true)
	w := listening{t, a}
	for range 2 {
		if err := w.runs("backup"); err == nil || a.graph.automation("backup").lastRun().StoppedBy != "" {
			t.Fatalf("it didn't run: %v, %+v", err, a.graph.automation("backup").lastRun())
		}
	}
}

func TestARunHasAnAppThatDidntOpenTriedAgain(t *testing.T) {
	a := testApp(t)
	open, works := filepath.Join(t.TempDir(), "open"), filepath.Join(t.TempDir(), "works")
	addApp(t, a, "bridge", "[ -e '"+open+"' ]\n", "[ -e '"+works+"' ] || exit 1\ntouch '"+open+"'\n", true)
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nneeds: [bridge]\n", "true\n")
	setEnabled(t, a, "backup", true)
	startDaemon(t, a, "backup")
	if err := <-byDaemon(a, "backup", false); err == nil || a.graph.automation("backup").lastRun().StoppedBy != "app:bridge" {
		t.Fatalf("its app doesn't open: %v, %+v", err, a.graph.automation("backup").lastRun())
	}
	touch(t, works)
	if err := <-byDaemon(a, "backup", false); err != nil {
		t.Fatalf("it would open now: %v", err)
	}
}
