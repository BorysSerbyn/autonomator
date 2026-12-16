//go:build unix

package cli

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func startEvents(t *testing.T, cfg, cursor string) (next func() (*occurrence.Observed, *string), stop func()) {
	t.Helper()
	cmd := exec.Command(ok(os.Executable())(t), "--config", cfg, "events")
	cmd.Env = append(os.Environ(), cliEnv+"=1", streams.CursorEnv+"="+cursor)
	stdout := ok(cmd.StdoutPipe())(t)
	must(t, cmd.Start())
	stop = func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if err := cmd.Wait(); err != nil {
			t.Errorf("events didn't end cleanly: %v", err)
		}
	}
	lines := make(chan []byte)
	go func() {
		in := bufio.NewScanner(stdout)
		for in.Scan() {
			lines <- append([]byte(nil), in.Bytes()...)
		}
		close(lines)
	}()
	next = func() (*occurrence.Observed, *string) {
		t.Helper()
		select {
		case l, open := <-lines:
			if !open {
				t.Fatal("events ended")
			}
			ev, cursor, err := streams.ParseLine(l, time.Now())
			if err != nil {
				t.Fatalf("%s: %v", l, err)
			}
			return ev, cursor
		case <-time.After(10 * time.Second):
			t.Fatal("nothing printed")
		}
		return nil, nil
	}
	return next, stop
}

func TestEventsPrintWhatComesAsAStreamsEvents(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	before := addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "before"}, time.Now().Add(-time.Minute))
	ancient := addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "ancient"}, time.Now().Add(-3*time.Hour))
	next, stop := startEvents(t, cfg, "")
	if _, cursor := next(); cursor == nil {
		t.Fatal("no cursor first")
	}
	after := addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "after"}, time.Now())
	must(t, runstatus.Write(a.Layout.RunStatus(), time.Now(), func(*runstatus.Status) (*runstatus.Status, error) {
		return &runstatus.Status{Reasons: []runstatus.Reason{{Text: "after waits for me to acknowledge it", Health: runstatus.HealthAttention}}}, nil
	}))
	got := map[string]occurrence.Observed{}
	var cursor string
	for len(got) < 2 || cursor == "" {
		ev, c := next()
		if c != nil {
			cursor = *c
			continue
		}
		if ev.Type == "notification" && ev.ID != after {
			t.Fatalf("on a first start, it printed one from before it (%s, before %s, ancient %s): %+v", ev.ID, before, ancient, ev)
		}
		got[ev.Type] = *ev
	}
	stop()
	if n := got["notification"]; n.Data["title"] != "after" {
		t.Fatalf("%+v", n)
	}
	if s := got["status"]; s.Data["health"] != string(runstatus.HealthAttention) || len(s.Data["reasons"].([]any)) == 0 {
		b, _ := json.Marshal(s)
		t.Fatalf("%s", b)
	}

	at, err := time.Parse(time.RFC3339Nano, cursor)
	if err != nil {
		t.Fatalf("cursor %q", cursor)
	}
	late := addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "written late, stamped earlier"}, at.Add(-time.Minute))
	next, stop = startEvents(t, cfg, cursor)
	defer stop()
	later := addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "later"}, time.Now())
	for seen := map[string]bool{}; !seen[late] || !seen[later]; {
		ev, _ := next()
		switch {
		case ev == nil:
		case ev.Type != "notification" || ev.ID == ancient:
			t.Fatalf("restarted, it printed %+v (a health it already had, or one long before its cursor)", ev)
		default:
			seen[ev.ID] = true
		}
	}
}
