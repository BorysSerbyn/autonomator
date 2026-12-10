package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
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
		if _, err := c.Exec(arg); err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %q", arg, err, want)
		}
	}
	if _, err := (CLI{Path: "/nonexistent/acme-auto", Command: "acme-auto"}).Exec(); err == nil ||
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
	_, err := c.PendingNotifications()
	if err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Errorf("err = %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("waited %s", took)
	}
}

func TestCallsRunTheCommandsAutonomatorUIRuns(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	c := fake(t, `echo "$*" >> '`+log+`'
case "$*" in
  "update --check --json") echo '{"current":"1.0.0","latest":"v1.1.0","updateAvailable":true,"updated":false,"inProgress":false,"note":"It restarts."}' ;;
  "notifications list --pending --json") echo '[{"id":"n1","at":"2026-11-17T08:00:00Z","kind":"failure","title":"standup failed","body":"why","routine":"standup","run":"r1","source":"system","waiting":false}]' ;;
  *) echo '{}' ;;
esac`)
	u, err := c.UpdateCheck()
	if err != nil || u != (UpdateOutput{Current: "1.0.0", Latest: "v1.1.0", UpdateAvailable: true, Note: "It restarts."}) {
		t.Fatalf("%+v %v", u, err)
	}
	n, err := c.PendingNotifications()
	at := time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)
	if err != nil || !reflect.DeepEqual(n, []Notification{{ID: "n1", At: at, Title: "standup failed", Body: "why", Routine: "standup", Run: "r1", Source: "system"}}) {
		t.Fatalf("%+v %v", n, err)
	}
	_ = c.MarkDelivered([]string{"n1", "n2"})
	_ = c.OpenRun("r1")
	_, _ = c.OpenNotification("n1")
	_, _ = c.StartUpdate()
	_, _ = c.UpdateProgress()
	for _, filter := range []string{"", "waiting", "system", "run"} {
		_, _ = c.Notifications(filter, 51)
	}
	_, _ = c.Notifications("", 0)
	b, _ := os.ReadFile(log)
	want := "update --check --json\nnotifications list --pending --json\nnotifications delivered n1 n2\n" +
		"runs show r1 --open\nnotifications open n1 --json\nupdate --detach --json\nupdate progress --json\n" +
		"notifications list --limit 51 --json\nnotifications list --waiting --limit 51 --json\n" +
		"notifications list --source system --limit 51 --json\nnotifications list --source run --limit 51 --json\n" +
		"notifications list --json\n"
	if string(b) != want {
		t.Fatalf("ran:\n%s\nwant:\n%s", b, want)
	}
}

func TestLogsAndReportCalls(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	c := fake(t, `for a in "$@"; do printf '[%s]' "$a" >> '`+log+`'; done; echo >> '`+log+`'
case "$2" in
  logs) echo '{"path":"/r/standup-logs.zip","name":"standup","runs":["standup/1"],"files":[{"name":"about.txt","bytes":120}]}' ;;
  report) echo '{"repo":"acme/auto","url":"https://github.com/acme/auto/issues/new?title=x","title":"x","body":"b",
    "logs":{"path":"/r/hook-open-meet-logs.zip","name":"open-meet","hook":true,"runs":[],"files":[]},"opened":true}' ;;
esac`)
	logs, err := c.ExportLogs("standup", false)
	if err != nil || logs.Path != "/r/standup-logs.zip" || len(logs.Runs) != 1 || logs.Files[0] != (LogFile{Name: "about.txt", Bytes: 120}) {
		t.Fatalf("%+v %v", logs, err)
	}
	_, _ = c.ExportLogs("open-meet", true)
	_, _ = c.ReportBug("standup", false, "Posts twice", "-- it posted\ntwice", false)
	r, err := c.ReportBug("open-meet", true, "", "", true)
	if err != nil || !r.Opened || r.Repo != "acme/auto" || r.Logs == nil || !r.Logs.Hook {
		t.Fatalf("%+v %v", r, err)
	}
	b, _ := os.ReadFile(log)
	want := strings.Join([]string{
		"[routines][logs][standup][--json]", "[hooks][logs][open-meet][--json]",
		"[routines][report][standup][--title=Posts twice][--description=-- it posted\ntwice][--json]",
		"[hooks][report][open-meet][--title=][--description=][--include-logs][--json]",
	}, "\n") + "\n"
	if string(b) != want {
		t.Fatalf("ran:\n%s\nwant:\n%s", b, want)
	}
}

func TestSigningInAndFiringHaveNoTimeLimit(t *testing.T) {
	orig := Timeout
	Timeout = 200 * time.Millisecond
	t.Cleanup(func() { Timeout = orig })
	c := fake(t, `sleep 0.4; echo '{"kind":"program","program":{"exitCode":0,"output":"ok","dryRun":true}}'`+"\n")
	if err := c.SignIn("tracker"); err != nil {
		t.Fatalf("sign-in stopped: %v", err)
	}
	if fired, err := c.FireHook("open-meet", `{"id":"1"}`, true); err != nil || fired.Program == nil || !fired.Program.DryRun {
		t.Fatalf("firing stopped: %+v %v", fired, err)
	}
	if _, err := c.Setup(); err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Fatalf("setup wasn't stopped: %v", err)
	}
}

func TestParseStatus(t *testing.T) {
	for line, ok := range map[string]bool{
		`{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","health":"ok","busy":false,"routines":[]}`:        true,
		`{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","health":"attention","busy":false,"routines":[]}`: true,
		`{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","health":"ok","busy":false,"routines":[]}`:        false,
		`{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","health":"great","busy":false,"routines":[]}`:     false,
		`not json`: false,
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
	c := fake(t, `[ "$*" = "status --watch" ] || exit 2
echo '{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","health":"ok","busy":true,"routines":[{"name":"a","enabled":true}]}'
echo 'garbage'
`)
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var got []*RunStatus
	done := make(chan struct{})
	go func() {
		c.Follow(ctx, func(s *RunStatus) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, s)
			if len(got) == 4 {
				cancel()
			}
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Follow didn't restart the watch")
	}
	mu.Lock()
	defer mu.Unlock()
	if got[0] == nil || !got[0].Busy || got[0].Routines[0].Name != "a" || got[1] != nil || got[2] == nil {
		t.Fatalf("got %+v", got)
	}
}

func TestTypesMatchTheContracts(t *testing.T) {
	for schema, v := range map[string]any{
		"status.schema.json":              RunStatus{},
		"notifications-list.schema.json":  []Notification{},
		"notifications-open.schema.json":  ClickOutput{},
		"update.schema.json":              UpdateOutput{},
		"update-progress.schema.json":     UpdateProgress{},
		"setup.schema.json":               SetupOutput{},
		"templates-list.schema.json":      []TemplateInfo{},
		"settings-list.schema.json":       []Setting{},
		"settings-set.schema.json":        Setting{},
		"settings-reset.schema.json":      Setting{},
		"routines-trust.schema.json":      TrustOutput{},
		"usage.schema.json":               Report{},
		"login-items-status.schema.json":  LoginItems{},
		"login-items-enable.schema.json":  LoginItems{},
		"login-items-start.schema.json":   RunningOutput{},
		"login-items-stop.schema.json":    RunningOutput{},
		"paths.schema.json":               Paths{},
		"routines-list.schema.json":       []RoutineInfo{},
		"routines-show.schema.json":       RoutineDetail{},
		"runs.schema.json":                RunsPage{},
		"runs-show.schema.json":           RunEntry{},
		"memory-list.schema.json":         []Memory{},
		"hooks-list.schema.json":          []HookInfo{},
		"hooks-show.schema.json":          HookDetail{},
		"hooks-trust.schema.json":         TrustOutput{},
		"hooks-fire.schema.json":          FireOutput{},
		"streams-list.schema.json":        []StreamInfo{},
		"streams-show.schema.json":        StreamDetail{},
		"streams-trust.schema.json":       StreamTrustOutput{},
		"permissions-request.schema.json": PermissionRequest{},
		"templates-outdated.schema.json":  []TemplateUpdate{},
		"templates-override.schema.json":  OverrideOutput{},
		"templates-skip.schema.json":      SkipOutput{},
		"routines-logs.schema.json":       LogsOutput{},
		"hooks-logs.schema.json":          LogsOutput{},
		"routines-report.schema.json":     ReportOutput{},
		"hooks-report.schema.json":        ReportOutput{},
		"remotes-list.schema.json":        []RemoteInfo{},
		"remotes-add.schema.json":         RemoteAdded{},
		"remotes-check.schema.json":       RemotesCheck{},
		"routines-catch-up.schema.json":   CatchUpOutput{},
		"hooks-catch-up.schema.json":      CatchUpOutput{},
		"routines-dismiss.schema.json":    Dismissed{},
		"hooks-dismiss.schema.json":       Dismissed{},
	} {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "cli", schema))
		if err != nil {
			t.Fatal(err)
		}
		var node map[string]any
		if err := json.Unmarshal(b, &node); err != nil {
			t.Fatal(err)
		}
		checkFields(t, schema, reflect.TypeOf(v), node)
	}
}

func checkFields(t *testing.T, where string, typ reflect.Type, node map[string]any) {
	t.Helper()
	for typ.Kind() == reflect.Slice || typ.Kind() == reflect.Pointer {
		if typ.Kind() == reflect.Slice {
			node, _ = node["items"].(map[string]any)
		}
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || typ == reflect.TypeOf(time.Time{}) {
		return
	}
	props, _ := node["properties"].(map[string]any)
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Anonymous {
			checkFields(t, where, f.Type, node)
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		prop, ok := props[name].(map[string]any)
		if !ok {
			t.Errorf("%s: no property %q (%s.%s)", where, name, typ.Name(), f.Name)
			continue
		}
		checkFields(t, where+"."+name, f.Type, prop)
	}
}
