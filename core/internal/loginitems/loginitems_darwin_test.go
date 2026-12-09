package loginitems

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDisabledLine(t *testing.T) {
	out := `disabled services = {
	"dev.x.autono.ui" => disabled
	"dev.x.autono.scheduler" => enabled
	"com.old.style" => true
	"com.old.other" => false
}`
	got := map[string]string{}
	for _, m := range disabledLine.FindAllStringSubmatch(out, -1) {
		got[m[1]] = m[2]
	}
	if got["dev.x.autono.ui"] != "disabled" || got["dev.x.autono.scheduler"] != "enabled" || got["com.old.style"] != "true" || len(got) != 4 {
		t.Fatalf("parsed %v", got)
	}
}

func fakeLaunchctl(t *testing.T) (string, func() []string) {
	t.Helper()
	agentExitWait, bootstrapRetry = 2*time.Second, 10*time.Millisecond
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "Library", "LaunchAgents"), 0o755); err != nil {
		t.Fatal(err)
	}
	return fakeTool(t, "launchctl", `case $1 in
print) l=${2##*/}; [ -f "$d/loaded.$l" ] || exit 113; echo "state = running"
  [ -s "$d/loaded.$l" ] && printf '\tpid = %s\n' "$(cat "$d/loaded.$l")"; exit 0 ;;
bootout) l=${2##*/}; [ -f "$d/loaded.$l" ] || exit 3; rm -f "$d/loaded.$l" ;;
bootstrap) l=$(basename "$3" .plist)
  if [ -s "$d/fail.$l" ] && [ "$(cat "$d/fail.$l")" -gt 0 ]; then
    echo $(( $(cat "$d/fail.$l") - 1 )) > "$d/fail.$l"; echo "Bootstrap failed: 5: Input/output error" >&2; exit 5
  fi
  : > "$d/loaded.$l" ;;
print-disabled) cat "$d/disabled" 2>/dev/null ;;
esac`)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStartLoadsTheSchedulerOnce(t *testing.T) {
	dir, calls := fakeLaunchctl(t)
	labels := Labels()
	home, _ := os.UserHomeDir()
	plist := filepath.Join(home, "Library", "LaunchAgents", labels["scheduler"]+".plist")
	if _, err := Start(labels); err == nil || !strings.Contains(err.Error(), "install") {
		t.Fatalf("not installed: %v", err)
	}
	writeFile(t, plist, "<plist/>")
	out, err := Start(labels)
	if err != nil || !out.Changed || out.Scheduler != "running" {
		t.Fatal(out, err)
	}
	if !hasCall(calls(), "launchctl bootstrap "+launchdDomain()+" "+plist) {
		t.Fatalf("%q", calls())
	}
	_ = os.Remove(filepath.Join(dir, "log"))
	out, err = Start(labels)
	if err != nil || out.Changed || hasCall(calls(), "launchctl bootstrap") {
		t.Fatal(out, err, calls())
	}
}

func TestStartLoadsAnAgentTurnedOffAndRetries(t *testing.T) {
	dir, calls := fakeLaunchctl(t)
	labels := Labels()
	home, _ := os.UserHomeDir()
	writeFile(t, filepath.Join(home, "Library", "LaunchAgents", labels["scheduler"]+".plist"), "<plist/>")
	writeFile(t, filepath.Join(dir, "disabled"), `disabled services = {
	"`+labels["scheduler"]+`" => disabled
}`)
	writeFile(t, filepath.Join(dir, "fail."+labels["scheduler"]), "2")
	if _, err := Start(labels); err != nil {
		t.Fatal(err)
	}
	var verbs []string
	for _, c := range calls() {
		if f := strings.Fields(c); len(f) > 1 && f[1] != "print" && f[1] != "print-disabled" {
			verbs = append(verbs, f[1])
		}
	}
	if strings.Join(verbs, " ") != "enable bootstrap bootstrap bootstrap disable" {
		t.Fatalf("%q", calls())
	}
	_ = os.Remove(filepath.Join(dir, "loaded."+labels["scheduler"]))
	writeFile(t, filepath.Join(dir, "fail."+labels["scheduler"]), "9")
	if _, err := Start(labels); err == nil || !strings.Contains(err.Error(), "Input/output error") {
		t.Fatal(err)
	}
}

func TestStopBootsOutTheSchedulerAndTheMenuBarApp(t *testing.T) {
	dir, calls := fakeLaunchctl(t)
	labels := Labels()
	writeFile(t, filepath.Join(dir, "loaded."+labels["scheduler"]), "")
	writeFile(t, filepath.Join(dir, "loaded."+labels["ui"]), "4242")
	out, err := Stop(labels, t.TempDir(), []int{os.Getpid(), 4242})
	if err != nil || !out.Changed || out.Scheduler != "stopped" || out.UIStopped {
		t.Fatal(out, err)
	}
	if !hasCall(calls(), "launchctl bootout "+launchdDomain()+"/"+labels["scheduler"]) ||
		hasCall(calls(), "launchctl bootout "+launchdDomain()+"/"+labels["ui"]) {
		t.Fatalf("%q", calls())
	}
	out, err = Stop(labels, t.TempDir(), []int{os.Getpid()})
	if err != nil || out.Changed || !out.UIStopped || !hasCall(calls(), "launchctl bootout "+launchdDomain()+"/"+labels["ui"]) {
		t.Fatal(out, err, calls())
	}
	sleeper, exited := startSleeper(t)
	uiExecutable = filepath.Base(sleeper.Path)
	t.Cleanup(func() { uiExecutable = "AutonomatorUI" })
	out, err = Stop(labels, filepath.Dir(sleeper.Path), []int{os.Getpid()})
	if err != nil || !out.UIStopped || !exited() {
		t.Fatal(out, err)
	}
}

func TestProcessesRunningReadsPS(t *testing.T) {
	ps := "  101 /Users/me/Applications/Acme Autonomator.app/Contents/MacOS/AutonomatorUI\n" +
		"  102 /Users/me/Applications/Other.app/Contents/MacOS/AutonomatorUI\n  103 /bin/zsh\n"
	got := processesRunning(ps, "/Users/me/Applications/Acme Autonomator.app/Contents/MacOS/AutonomatorUI")
	if len(got) != 1 || got[0] != 101 {
		t.Fatal(got)
	}
}
