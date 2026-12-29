package cli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func fake(t *testing.T, body string) CLI {
	t.Helper()
	path := filepath.Join(t.TempDir(), "acme-auto")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return CLI{Path: path, Command: "acme-auto"}
}

func TestFailuresAreTheCoresWords(t *testing.T) {
	c := fake(t, `case $1 in
  json) echo '{"error": "no such run"}'; echo "Error: no such run" >&2; exit 1 ;;
  text) echo "Error: config doesn't load" >&2; exit 1 ;;
  partial) echo "Overrode the routine standup, still trusted."; echo '{"error": "the build of inbox failed"}'; echo "Error: x" >&2; exit 1 ;;
  *) exit 3 ;;
esac`)
	for arg, want := range map[string]string{"json": "no such run", "text": "config doesn't load",
		"partial": "the build of inbox failed", "silent": "acme-auto failed"} {
		if _, err := c.exec(Timeout, []string{arg}); err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %q", arg, err, want)
		}
	}
	if _, err := (CLI{Path: "/nonexistent/acme-auto", Command: "acme-auto"}).exec(Timeout, nil); err == nil ||
		err.Error() != "couldn't start acme-auto" {
		t.Errorf("missing CLI: %v", err)
	}
}

func TestAHungCommandTimesOut(t *testing.T) {
	orig := Timeout
	Timeout = 200 * time.Millisecond
	t.Cleanup(func() { Timeout = orig })
	c := fake(t, "exec sleep 30\n")
	start := time.Now()
	_, err := c.Paths()
	if err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Errorf("err = %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("waited %s", took)
	}
}

func TestCommandsRunWithTheirFlagsAndArgumentsLast(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	c := fake(t, `echo "$*" >> '`+log+`'
case "$*" in
  "update --check --json") echo '{"current":"1.0.0","latest":"v1.1.0","updateAvailable":true,"updated":false,"inProgress":false,"note":"It restarts."}' ;;
  "notifications delivered --json -- n1 n2") echo '{"delivered":["n1"]}' ;;
  "notifications list --pending --json") echo '[{"id":"n1","at":"2026-11-17T08:00:00Z","title":"standup failed","body":"why","routine":"standup","run":"r1","source":"system","waiting":false}]' ;;
  *) echo '{}' ;;
esac`)
	u, err := c.Update(UpdateFlags{Check: true})
	if err != nil || u != (contract.UpdateOutput{Current: "1.0.0", Latest: "v1.1.0", UpdateAvailable: true, Note: "It restarts."}) {
		t.Fatalf("%+v %v", u, err)
	}
	n, err := c.NotificationsList(NotificationsListFlags{Pending: true})
	at := time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)
	if err != nil || !reflect.DeepEqual(n, []contract.ListedNotification{{Notification: contract.Notification{ID: "n1", At: at, Source: "system", Title: "standup failed", Body: "why",
		RunStatusTarget: contract.RunStatusTarget{Hook: "standup", Run: "r1"}}}}) {
		t.Fatalf("%+v %v", n, err)
	}
	if out, err := c.NotificationsDelivered([]string{"n1", "n2"}, NotificationsDeliveredFlags{}); err != nil || !slices.Equal(out.Delivered, []string{"n1"}) {
		t.Fatalf("%+v %v", out, err)
	}
	_, _ = c.RunsShow("r1", RunsShowFlags{Open: true})
	_, _ = c.Runs("standup", RunsFlags{Limit: new(0)})
	_, _ = c.NotificationsList(NotificationsListFlags{Source: "run", Limit: new(51)})
	_, _ = c.MemoryAdd("- buy milk", MemoryAddFlags{Routine: "standup"})
	_, _ = c.TemplatesInstall("digest", TemplatesInstallFlags{Set: []string{"a=1", "b=2"}})
	b, _ := os.ReadFile(log)
	want := "update --check --json\nnotifications list --pending --json\nnotifications delivered --json -- n1 n2\n" +
		"runs show --open --json -- r1\nruns --limit 0 --json -- standup\n" +
		"notifications list --limit 51 --source run --json\nmemory add --routine standup --json -- - buy milk\n" +
		"templates install --set a=1 --set b=2 --json -- digest\n"
	if string(b) != want {
		t.Fatalf("ran:\n%s\nwant:\n%s", b, want)
	}
}

func TestWithinGivesOneCallItsOwnTimeLimit(t *testing.T) {
	orig := Timeout
	Timeout = 200 * time.Millisecond
	t.Cleanup(func() { Timeout = orig })
	c := fake(t, "sleep 1; echo '{}'\n")
	if _, err := c.Paths(); err == nil {
		t.Fatal("the default limit didn't apply")
	}
	if _, err := c.Within(5 * time.Second).Paths(); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestActionsRunTheirOwnCommand(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	c := fake(t, `for a in "$@"; do printf '[%s]' "$a" >> '`+log+`'; done; echo >> '`+log+`'
case "$2" in
  logs) echo '{"path":"/r/standup-logs.zip","name":"standup","runs":["standup/1"],"files":[{"name":"about.txt","bytes":120}]}' ;;
  *) echo '{}' ;;
esac`)
	actions := []contract.Action{
		{Name: "logs", Command: []string{"routines", "logs", "standup"}},
		{Name: "report", Command: []string{"routines", "report", "homelab:open-meet"}},
		{Name: "sign-in", Command: []string{"auth", "login", "open-meet"}},
	}
	var logs contract.LogsOutput
	if err := c.Act(&logs, actions, "logs"); err != nil || logs.Path != "/r/standup-logs.zip" || logs.Files[0] != (contract.LogFile{Name: "about.txt", Bytes: 120}) {
		t.Fatalf("%+v %v", logs, err)
	}
	if err := c.Act(nil, actions, "report", "--title=Posts twice", "--description=-- it posted\ntwice"); err != nil {
		t.Fatal(err)
	}
	if err := c.Act(nil, actions, "sign-in"); err != nil {
		t.Fatal(err)
	}
	if err := c.Act(nil, actions, "delete"); err == nil {
		t.Fatal("ran an action it wasn't offered")
	}
	b, _ := os.ReadFile(log)
	want := strings.Join([]string{
		"[routines][logs][standup][--json]",
		"[routines][report][homelab:open-meet][--title=Posts twice][--description=-- it posted\ntwice][--json]",
		"[auth][login][open-meet][--browser]",
	}, "\n") + "\n"
	if string(b) != want {
		t.Fatalf("ran:\n%s\nwant:\n%s", b, want)
	}
}

func TestSigningInAndFiringHaveNoTimeLimit(t *testing.T) {
	orig := Timeout
	Timeout = 50 * time.Millisecond
	t.Cleanup(func() { Timeout = orig })
	c := fake(t, `sleep 0.1; echo '{"program":{"exitCode":0,"output":"ok","dryRun":true}}'`+"\n")
	if err := c.Act(nil, []contract.Action{{Name: "sign-in", Command: []string{"auth", "login", "tracker"}}}, "sign-in"); err != nil {
		t.Fatalf("sign-in stopped: %v", err)
	}
	fire := []contract.Action{{Name: "fire-dry-run", Command: []string{"run", "open-meet", "--dry-run"}}}
	var fired contract.RunOutput
	if err := c.Await(&fired, fire, "fire-dry-run", "--event-json", `{"id":"1"}`); err != nil || fired.Program == nil || !fired.Program.DryRun {
		t.Fatalf("firing stopped: %+v %v", fired, err)
	}
	if _, err := c.Setup(SetupFlags{}); err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Fatalf("setup wasn't stopped: %v", err)
	}
}

func TestParseStatus(t *testing.T) {
	for line, ok := range map[string]bool{
		`{"schemaVersion":5,"nodes":[{"key":"core","status":{"health":"ok","idling":true}}]}`:        true,
		`{"schemaVersion":5,"nodes":[{"key":"core","status":{"health":"attention","idling":true}}]}`: true,
		`{"schemaVersion":2,"nodes":[{"key":"core","status":{"health":"ok","idling":true}}]}`:        false,
		`{"schemaVersion":5,"nodes":[{"key":"core","status":{"health":"great","idling":true}}]}`:     false,
		`{"schemaVersion":5,"nodes":[]}`: false,
		`not json`:                       false,
	} {
		if got := ParseStatus([]byte(line)) != nil; got != ok {
			t.Errorf("%s: read %v", line, got)
		}
	}
}

func TestFollowRestartsTheWatch(t *testing.T) {
	saved := RestartDelay
	RestartDelay = 10 * time.Millisecond
	t.Cleanup(func() { RestartDelay = saved })
	c := fake(t, `[ "$*" = "status --watch --detail all" ] || exit 2
echo '{"schemaVersion":5,"nodes":[{"key":"core","name":"a","status":{"health":"ok","idling":false}}]}'
echo 'garbage'
`)
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var got []*contract.RunStatus
	done := make(chan struct{})
	go func() {
		c.Follow(ctx, func(line []byte) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, ParseStatus(line))
			if len(got) == 4 {
				cancel()
			}
		}, "status", "--watch", "--detail", "all")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Follow didn't restart the watch")
	}
	mu.Lock()
	defer mu.Unlock()
	if got[0] == nil || Head(got[0]).Status.Idling || Head(got[0]).Name != "a" || got[1] != nil || got[2] == nil {
		t.Fatalf("got %+v", got)
	}
}

func TestAWatchThatStartsAgainIsAskedTheLastQuestionAgain(t *testing.T) {
	saved := RestartDelay
	RestartDelay = 10 * time.Millisecond
	t.Cleanup(func() { RestartDelay = saved })
	w := fake(t, `while read question; do
  echo "$question"
  [ "$question" = second ] && exit
done
`).Watch("status")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var answers []string
	w.Ask([]byte("first"))
	w.Follow(ctx, func(line []byte) {
		switch answers = append(answers, string(line)); len(answers) {
		case 1:
			w.Ask([]byte("second"))
		case 3:
			cancel()
		}
	})
	if !slices.Equal(answers, []string{"first", "second", "second"}) {
		t.Fatalf("it answered %q", answers)
	}
}
