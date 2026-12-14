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

func TestEventsPrintWhatComesAsAStreamsEvents(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	before := addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "before"}, time.Now())
	cmd := exec.Command(ok(os.Executable())(t), "--config", a.Layout.Config(), "events")
	cmd.Env = append(os.Environ(), cliEnv+"=1", streams.CursorEnv+"=")
	stdout := ok(cmd.StdoutPipe())(t)
	must(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if err := cmd.Wait(); err != nil {
			t.Errorf("events didn't end cleanly: %v", err)
		}
	})
	lines := make(chan []byte)
	go func() {
		in := bufio.NewScanner(stdout)
		for in.Scan() {
			lines <- append([]byte(nil), in.Bytes()...)
		}
		close(lines)
	}()
	next := func() []byte {
		t.Helper()
		select {
		case l, open := <-lines:
			if !open {
				t.Fatal("events ended")
			}
			return l
		case <-time.After(10 * time.Second):
			t.Fatal("nothing printed")
		}
		return nil
	}
	if _, cursor, err := streams.ParseLine(next(), time.Now()); err != nil || cursor == nil {
		t.Fatalf("no cursor first: %v", err)
	}
	after := addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "after"}, time.Now())
	must(t, runstatus.SetSetup(a.Layout.RunStatus(), []string{"Sign in to Slack"}, time.Now()))
	got := map[string]occurrence.Observed{}
	for len(got) < 2 {
		ev, _, err := streams.ParseLine(next(), time.Now())
		if err != nil || ev == nil {
			t.Fatalf("not an event: %v", err)
		}
		got[ev.Type] = *ev
	}
	if n := got["notification"]; n.ID != after || n.ID == before || n.Data["title"] != "after" {
		t.Fatalf("%+v", n)
	}
	if s := got["status"]; s.Data["health"] != string(runstatus.HealthError) || len(s.Data["reasons"].([]any)) == 0 {
		b, _ := json.Marshal(s)
		t.Fatalf("%s", b)
	}
}
