//go:build unix

package engine

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func addPinged(t *testing.T, a *App, name, from string, trusted bool) *automationDefinition {
	t.Helper()
	if _, err := ownOf(a).Add(context.Background(), Hooks, name, from, false); err != nil {
		t.Fatal(err)
	}
	x := ok(a.InstalledAutomation(name))(t)
	if trusted {
		if err := a.TrustNow(x.Name()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := asked(a).SetEnabled(x.Store(), x.Name(), true); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	for range 2 {
		if err := sensedNow(a, a.graph.automation(name), a.graph.automation(name).readPing); err != nil {
			t.Fatal(err)
		}
	}
	return x
}

func pingURLOf(t *testing.T, a *App, x *automationDefinition) string {
	t.Helper()
	return ok(asked(a).ShownHook(x.Name()))(t).PingURL
}

func TestTheDeadManSwitchExampleRunsOnItsThreeEvents(t *testing.T) {
	a := testApp(t)
	x := addPinged(t, a, "backup-check", filepath.Join("..", "..", "..", "examples", "dead-man-switch", automations.ProgramFile), true)
	if url := pingURLOf(t, a, x); !strings.HasPrefix(url, "http://127.0.0.1:") || !strings.Contains(url, "/ping/") {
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

func TestAPingAddressIsMadeWithinSeconds(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\n", "true\n")
	startDaemon(t, a, "backup")
	ok(NewCommandsOwn(a.Layout, a.Plugins.Secrets).Add(t.Context(), Hooks, "backup-check", filepath.Join("..", "..", "..", "examples", "dead-man-switch", automations.ProgramFile), false))(t)
	waitUntil(t, "its address", func() bool {
		v, err := NewClient(a.Layout).ShownHook("backup-check")
		return err == nil && v.PingURL != ""
	})
}

func TestAPingAddressMadeButNotReadYetIsKept(t *testing.T) {
	a := testApp(t)
	x := addPinged(t, a, "backup-check", filepath.Join("..", "..", "..", "examples", "dead-man-switch", automations.ProgramFile), true)
	n, was := a.graph.automation(x.Name()), pingURLOf(t, a, x)
	n.ping.Store(&pingKept{})
	if err := a.graph.run(t.Context(), a.graph.hook("make the ping address of automation "+n.name)); err != nil {
		t.Fatal(err)
	}
	if err := sensedNow(a, n, n.readPing); err != nil {
		t.Fatal(err)
	}
	if is := pingURLOf(t, a, x); was == "" || is != was {
		t.Fatalf("its URL was %q, and is %q", was, is)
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
	if _, err := asked(a).SetSetting(settings.PingsPort, strconv.Itoa(port)); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeExe(t, src, "act", "cat >> got.jsonl\n")
	desc := filepath.Join(src, automations.ProgramFile)
	writeFile(t, desc, "executable: ./act\nwrites: false\non: {stream: pings}\n")
	backup, other, untrusted := addPinged(t, a, "backup-check", desc, true), addPinged(t, a, "other-check", desc, true), addPinged(t, a, "edited-check", desc, false)
	url := pingURLOf(t, a, backup)
	if !strings.HasPrefix(url, "http://127.0.0.1:"+strconv.Itoa(port)+"/ping/") || url == pingURLOf(t, a, other) {
		t.Fatalf("their URLs: %q", url)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := begun(t, newPipeline(ctx, a))
	defer p.stop()
	a.graph.writer.onEachChange(nil, p.runAndWait)
	synced(t, p)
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
		b, _ := os.ReadFile(filepath.Join(a.Layout.ProgramData(name), "got.jsonl"))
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
	if code := get(pingURLOf(t, a, untrusted)); code != http.StatusNotFound {
		t.Fatalf("one that isn't trusted: %d", code)
	}
	was := pingURLOf(t, a, other)
	writeFile(t, desc, "executable: ./act\nwrites: false\non: {stream: cal}\n")
	if _, err := ownOf(a).Add(context.Background(), Hooks, other.Name(), desc, true); err != nil {
		t.Fatal(err)
	}
	if _, err := asked(a).Delete(Hooks, other.Name()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, desc, "executable: ./act\nwrites: false\non: {stream: pings}\n")
	if again := addPinged(t, a, other.Name(), desc, true); pingURLOf(t, a, again) == was {
		t.Fatal("one added again under a deleted one's name pings at its URL")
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
	at := func(day, hour, minute, second int) time.Time {
		return time.Date(2026, 11, day, hour, minute, second, 0, time.Local)
	}
	ticks := ticksOn(t, p)
	tick := func(now time.Time) {
		t.Helper()
		ticks(now)
		p.disp.Wait()
	}
	tick(at(18, 8, 0, 0))
	hear(p, "cal", event("started", "meeting.started", at(18, 9, 10, 0)))
	tick(at(18, 9, 29, 30))
	tick(at(18, 9, 30, 30))
	tick(at(19, 9, 29, 30))
	tick(at(19, 9, 30, 30))
	if got := gotEvents(a, "standup-check"); !slices.Equal(got, []string{"started", occurrence.Missed + ":" + occurrence.Key(at(19, 9, 0, 0))}) {
		t.Fatalf("it got %v", got)
	}
}

func TestAnAutomationIsRedWhileWhatItHearsPingsOnCantListen(t *testing.T) {
	a := testApp(t)
	taken := ok(net.Listen("tcp", "127.0.0.1:0"))(t)
	defer taken.Close()
	if _, err := asked(a).SetSetting(settings.PingsPort, strconv.Itoa(taken.Addr().(*net.TCPAddr).Port)); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeExe(t, src, "act", "true\n")
	desc := filepath.Join(src, automations.ProgramFile)
	writeFile(t, desc, "executable: ./act\nwrites: false\non: {stream: pings}\n")
	addPinged(t, a, "backup-check", desc, true)
	p := pipelineOf(t, a)
	defer p.stop()
	synced(t, p)
	const says = "can't listen for pings"
	waitUntil(t, "the port to be found taken", func() bool { return problemSaying(judgedStatus(t, a, time.Now()).Reaching(), says) != nil })
	s := judgedStatus(t, a, time.Now())
	if row := s.Row("backup-check"); row.Health != runstatus.HealthError || problemSaying(row.Problems, says) == nil {
		t.Fatalf("the automation: %+v", row)
	}
	if notices := reporters.Told(s, reporters.Memory{}); len(notices) != 0 {
		t.Fatalf("I'm told of it: %+v", notices)
	}
	if why := problemSaying(s.Reaching(), says); why.Node != "ping addresses" {
		t.Fatalf("it's a problem of %s", why.Node)
	}
	if rows := viewOf(t, a, ok(a.InstalledAutomation("backup-check"))(t)).Dependencies; len(rows) != 0 {
		t.Fatalf("it's listed as something to install or set up: %+v", rows)
	}
	setEnabled(t, a, "backup-check", false)
	synced(t, p)
	if got := judgedStatus(t, a, time.Now()).Reaching(); problemSaying(got, says) != nil {
		t.Fatalf("once nothing listens for pings: %+v", got)
	}
}

type noPingFor struct {
	secrets.Store
	name string
}

func (s noPingFor) Set(key, value string) error {
	if key == pingKey(s.name) {
		return errors.New("the keyring is locked")
	}
	return s.Store.Set(key, value)
}

func TestAnAddressThatCantBeMadeIsItsOwnAutomationsProblem(t *testing.T) {
	a := testApp(t)
	desc := filepath.Join("..", "..", "..", "examples", "dead-man-switch", automations.ProgramFile)
	a.Plugins.Secrets = noPingFor{a.Plugins.Secrets, "locked"}
	addPinged(t, a, "fine", desc, true)
	addPinged(t, a, "locked", desc, true)
	for _, h := range a.graph.automation("locked").hooks {
		if strings.HasPrefix(h.Name(), "make the ping address") {
			_ = ranByHand(h)
		}
	}
	s := judgedStatus(t, a, time.Now())
	if why := problemSaying(s.Reaching(), "the keyring is locked"); why == nil || why.Node != "automation:locked" {
		t.Fatalf("the address that couldn't be made: %+v", s.Reaching())
	}
	if got := s.Row("fine"); got.Health != runstatus.HealthOK || pingURLOf(t, a, a.graph.automation("fine").definition.Load()) == "" {
		t.Fatalf("the other automation: %+v", got)
	}
}
