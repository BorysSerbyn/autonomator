//go:build unix

package engine

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func addPinged(t *testing.T, a *App, name, from string) *Automation {
	t.Helper()
	if _, _, err := a.Add(context.Background(), store.Writers(), name, from, false); err != nil {
		t.Fatal(err)
	}
	x := ok(a.Runnable(name))(t)
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	if err := a.SetEnabled(x, true); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	return x
}

func TestTheHealthCheckExampleRunsOnItsThreeEvents(t *testing.T) {
	a := testApp(t)
	x := addPinged(t, a, "backup-check", filepath.Join("..", "..", "..", "examples", "health-check", store.ProgramFile))
	if url := ok(a.PingURL(x))(t); !strings.HasPrefix(url, "http://127.0.0.1:") || !strings.Contains(url, "/ping/") {
		t.Fatalf("its URL: %q", url)
	}
	if v := viewOf(t, a, x); v.Expect == nil || v.Expect.Schedule != "0 3 * * *" || v.Expect.Grace != "1h" {
		t.Fatalf("its expectation: %+v", v.Expect)
	}
	p := listen(t, a)
	for _, fired := range []struct {
		typ  string
		want runstatus.Outcome
	}{{"ping", runstatus.OutcomeSuccess}, {"failed", runstatus.OutcomeFailed}, {occurrence.Missed, runstatus.OutcomeFailed}} {
		now := time.Now()
		occ := ok(a.RunNow(x, &occurrence.Observed{ID: fired.typ, Type: fired.typ, At: now}, now))(t)
		p.disp.Submit(context.Background(), dueOf(RunConfig{Trigger: occurrence.Trigger{Staleness: time.Hour}}, occ))
		p.disp.Wait()
		if run := lastRunOf(a, x.Name()); run == nil || run.Outcome != fired.want {
			t.Fatalf("on %s: %+v", fired.typ, run)
		}
	}
}

func TestAPingRunsOnlyTheAutomationWhoseURLItIs(t *testing.T) {
	a := testApp(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if _, err := a.SetSetting(PingsPortSetting, strconv.Itoa(port)); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeExe(t, src, "act", "cat >> got.jsonl\n")
	desc := filepath.Join(src, store.ProgramFile)
	writeFile(t, desc, "executable: ./act\nwrites: false\non: {stream: pings}\n")
	backup, other := addPinged(t, a, "backup-check", desc), addPinged(t, a, "other-check", desc)
	url := ok(a.PingURL(backup))(t)
	if !strings.HasPrefix(url, "http://127.0.0.1:"+strconv.Itoa(port)+"/ping/") || url == ok(a.PingURL(other))(t) {
		t.Fatalf("their URLs: %q", url)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := newPipeline(ctx, a)
	defer p.stop()
	p.sync(ctx, a, daemonPass(t, a))
	get := func(url string) int {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			resp, err := http.Get(url)
			if err == nil {
				_ = resp.Body.Close()
				return resp.StatusCode
			}
			if time.Now().After(deadline) {
				t.Fatal(err)
			}
		}
	}
	types := func(name string) []string {
		b, _ := os.ReadFile(filepath.Join(dataOf(a, name), "got.jsonl"))
		var out []string
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			for _, typ := range []string{"ping", "failed"} {
				if strings.Contains(line, `"type":"`+typ+`"`) {
					out = append(out, typ)
				}
			}
		}
		return out
	}
	if code := get(url); code != http.StatusOK {
		t.Fatalf("a ping: %d", code)
	}
	if code := get(url + "?fail"); code != http.StatusOK {
		t.Fatalf("a failure: %d", code)
	}
	waitUntil(t, "its two events", func() bool { return len(types(backup.Name())) == 2 })
	if got := types(backup.Name()); !slices.Equal(got, []string{"ping", "failed"}) {
		t.Fatalf("it heard %v", got)
	}
	if code := get(strings.TrimSuffix(url, url[strings.LastIndex(url, "/")+1:]) + "nobodys"); code != http.StatusNotFound {
		t.Fatalf("an unknown ID: %d", code)
	}
	if got := types(other.Name()); len(got) != 0 {
		t.Fatalf("the other one heard %v", got)
	}
}

func TestAWindowWithAnEventHeardIsNotMissed(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5s\n", "true\n")
	addOnEvents(t, a, "standup-check", "routine.yaml", recordingHook+"staleness: 2000h\nexpect: {schedule: \"0 9 * * *\", grace: 30m}\n", "cat >> got.jsonl\n")
	p := listen(t, a)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 11, day, hour, minute, 0, 0, time.Local) }
	tick := func(now time.Time) {
		t.Helper()
		ps := daemonPass(t, a)
		ps.now = now
		if err := p.tick(context.Background(), ps); err != nil {
			t.Fatal(err)
		}
		p.disp.Wait()
	}
	tick(at(18, 8, 0))
	hear(p, "cal", event("started", "meeting.started", at(18, 9, 10)))
	tick(at(18, 9, 30))
	tick(at(19, 9, 30))
	if got := gotEvents(a, "standup-check"); !slices.Equal(got, []string{"started", occurrence.Missed + ":" + occurrence.Key(at(19, 9, 0))}) {
		t.Fatalf("it got %v", got)
	}
}
