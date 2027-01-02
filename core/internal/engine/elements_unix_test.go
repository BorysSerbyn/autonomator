//go:build unix

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestNoTwoHooksHaveOneName(t *testing.T) {
	a := testApp(t)
	for _, s := range stores {
		writeFile(t, s.file(a.Layout, "bridge"), "")
	}
	g := loaded(a)
	if n := len(slices.Collect(installed[needsTrust](g))); n != len(stores) {
		t.Fatalf("%d things called bridge", n)
	}
	seen := map[string]bool{}
	for h := range g.hooks {
		if seen[h.Name()] {
			t.Errorf("two hooks are called %q", h.Name())
		}
		seen[h.Name()] = true
	}
}

func elementNamed(n thing, name string) *runstatus.Element {
	es := verdictNow(n).Elements
	if i := slices.IndexFunc(es, func(e runstatus.Element) bool { return e.Name == name }); i >= 0 {
		return &es[i]
	}
	return nil
}

func TestTwoOfAKindAreTendedAlikeByShortNamesThatLeaveThemOut(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"backup", "digest"} {
		trustedProgram(t, a, name, "", "true\n")
		addStream(t, a, "on-"+name, "executable: ./watch\nmode: live\n", "true\n")
	}
	shorts := map[string][]string{}
	for n := range all[thing](loaded(a)) {
		for _, e := range verdictNow(n).Elements {
			shorts[n.Key()] = append(shorts[n.Key()], e.Short)
			if _, name, installed := strings.Cut(n.Key(), ":"); installed && strings.Contains(e.Short, name) {
				t.Errorf("%s is short for %s, and names its thing", e.Short, e.Name)
			}
		}
	}
	for _, kind := range []string{"automation:", "stream:on-"} {
		if one, other := shorts[kind+"backup"], shorts[kind+"digest"]; len(one) == 0 || !slices.Equal(one, other) {
			t.Errorf("one %s is tended by %q, the other by %q", kind, one, other)
		}
	}
}

func TestOnlyAPingedAutomationHasAPingAddressTended(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	trustedProgram(t, a, "pinged", "on: {stream: pings}\n", "true\n")
	g := loaded(a)
	for name, tended := range map[string]bool{"backup": false, "pinged": true} {
		if e := elementNamed(g.automation(name), "read the ping address of automation "+name); (e != nil) != tended {
			t.Errorf("%s: its ping address is read by %+v", name, e)
		}
	}
}

func TestAStreamOfMineHidesTheAppsUntilItGoes(t *testing.T) {
	a := testApp(t)
	shown := func() bool {
		g := loaded(a)
		return published(&judgedOn(t, a, g, time.Now()).Status, "stream:app-events").Key != ""
	}
	addStream(t, a, "app-events", "executable: ./watch\nmode: live\n", "true\n")
	if shown() {
		t.Fatal("the app's events are still given beside my stream of that name")
	}
	if err := os.RemoveAll(filepath.Join(a.Layout.Streams(), "app-events")); err != nil {
		t.Fatal(err)
	}
	if !shown() {
		t.Fatal("the app's events don't come back once my stream is gone")
	}
}

func TestACheckOfASignInNothingUsesSaysNothing(t *testing.T) {
	a := testApp(t)
	a.Plugins.Secrets = &failingSecrets{Store: secrets.NewMemory(), failing: true}
	gather[*SignIn](a.graph)
	if s := judgedStatus(t, a, time.Now()); len(s.Reaching()) != 0 {
		t.Fatalf("a sign-in nothing uses: %+v", s.Reaching())
	}
}

func TestPermissionsThatCantBeCheckedAreAttentionOnTheirSystem(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{"camera": permissions.Missing})
	was := checkAll
	checkAll = func() (map[string]permissions.Status, error) { return checkHere(), errors.New("no child") }
	t.Cleanup(func() { checkAll = was })
	a := testApp(t)
	_ = ranByHand(a, a.graph.permissionSystem().checker)
	reaching := judgedStatus(t, a, time.Now()).Reaching()
	if len(reaching) != 1 || reaching[0].Node != "permissions" || reaching[0].Health != runstatus.HealthAttention || reaching[0].Text != "can't check permissions: no child" {
		t.Fatalf("a check that couldn't run, with a permission missing that nothing needs: %+v", reaching)
	}
}

func TestAThingHasRecoveredOnceNothingOnItIsRed(t *testing.T) {
	a := testApp(t)
	n := a.graph.dataFolder()
	var broke error
	keep := a.graph.actuator(n, does("try"), fixAndRestart(), pace{}, func(*App) toOutside { return doing(func(context.Context) error { return broke }) }, changeTo(n))
	watch := n.streams[0]
	if err := fails(a, watch.Name, "too many watches"); err != nil {
		t.Fatal(err)
	}
	told := func(want ...string) {
		t.Helper()
		_ = ranByHand(a, keep)
		var got []string
		for _, notice := range reporters.Told(judgedStatus(t, a, time.Now()), a.graph.notifyTool().told()) {
			got = append(got, notice.Title)
			if err := a.graph.writer.apply(Notification{Notice: notice}); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("told %q, want %q", got, want)
		}
	}
	told()
	broke = errors.New("it broke")
	told("can't try: it broke")
	told()
	broke = nil
	told()
	if err := a.graph.writer.apply(&streamReading{Name: watch.Name, Read: streams.Read{At: time.Now(), Worked: true}}); err != nil {
		t.Fatal(err)
	}
	told("data folder recovered")
}

func TestWhatWasToldOfAnActuatorIsToldOfItsThing(t *testing.T) {
	a := testApp(t)
	sent := ok(archive.Open(a.Layout.Notices(), sentKept))(t)
	about := map[string]string{
		"actuator:keep bridge-app open": "app:bridge-app", "actuator:install updates": "installed app", "actuator:use the login shell's PATH": "login shell",
		"actuator:connect the MCP server":        "MCP endpoint",
		"actuator:ask for the camera permission": "permission:camera", "plugin:cal": "plugin:cal",
	}
	var want []string
	for former, thing := range about {
		ok(sent.Append(reporters.Notice{Notification: notifications.Notification{Title: former, At: time.Now()}, About: former, Red: true}))(t)
		want = append(want, thing)
	}
	if err := redsOnTheirThings(&App{Layout: a.Layout}, nil); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range ok(archive.Open(a.Layout.Notices(), sentKept))(t).Kept() {
		if about[n.Title] != n.About || !n.Red {
			t.Errorf("%s is about %s", n.Title, n.About)
		}
		got = append(got, n.About)
	}
	slices.Sort(got)
	if slices.Sort(want); !slices.Equal(got, want) {
		t.Fatalf("after: %s", strings.Join(got, ", "))
	}
}

func TestAnUpgradeTellsNothingOfStateFilesThatCouldntBeWritten(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		a := testApp(t)
		trustedProgram(t, a, "backup", "", "true\n")
		if file := a.Layout.StateOf("automation:backup"); blocked {
			_ = os.Remove(file)
			long := time.Now().Add(-time.Hour)
			if err := errors.Join(os.Mkdir(file, 0o700), os.Chtimes(file, long, long)); err != nil {
				t.Fatal(err)
			}
		}
		ok(a.graph.notifyTool().notices().Append(reporters.Notice{Notification: notifications.Notification{At: time.Now()}, About: formerStateFilesKey, Red: true}))(t)
		if err := redsOnTheirThings(a, nil); err != nil {
			t.Fatal(err)
		}
		for _, h := range a.graph.automation("backup").hooks {
			if strings.HasPrefix(h.Name(), "keep the state file") {
				_ = ranByHand(a, h)
			}
		}
		s := judgedStatus(t, a, time.Now())
		if failing := problemSaying(s.Reaching(), "can't keep the state file") != nil; failing != blocked {
			t.Fatalf("blocked %t: %+v", blocked, s.Reaching())
		}
		if told := reporters.Told(s, a.graph.notifyTool().told()); len(told) != 0 {
			t.Fatalf("blocked %t: told %+v", blocked, told)
		}
	}
}
