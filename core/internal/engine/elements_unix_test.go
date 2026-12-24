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
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestNoTwoHooksHaveOneName(t *testing.T) {
	a := testApp(t)
	for _, s := range stores {
		writeFile(t, s.file(a.Layout, "bridge"), "")
	}
	g := loaded(a)
	if n := len(installed[UserDefined](g)); n != len(stores) {
		t.Fatalf("%d things called bridge", n)
	}
	seen := map[string]bool{}
	for _, h := range g.ownHooks() {
		if seen[h.Name] {
			t.Errorf("two hooks are called %q", h.Name)
		}
		seen[h.Name] = true
	}
}

func TestASensorSaysWhichOtherThingsItWritesOnto(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{"camera": permissions.Missing})
	a := testApp(t)
	if err := errors.Join(config.SetRemote(a.Layout.Config(), "homelab", config.RemoteCore{Destination: "me@homelab", Command: "autono"}),
		config.SetServer(a.Layout.Config(), "cal", config.Server{Command: "false"})); err != nil {
		t.Fatal(err)
	}
	trustedProgram(t, a, "backup", "on: {stream: pings}\n", "true\n")
	addStream(t, a, "mail", "executable: ./watch\nmode: live\n", "true\n")
	addApp(t, a, "bridge", "true\n", "true\n", true)
	g := loaded(a)
	var changed []string
	g.loop.onEachChange(func(keys []string, _ bool) func(context.Context) error {
		changed = append(changed, keys...)
		return nil
	}, nil, nil)
	wrote := 0
	for _, n := range allKept[thing](g) {
		for _, h := range n.ownHooks() {
			e := elementNamed(n, h.Name)
			if e == nil || e.Kind != runstatus.Sensor {
				continue
			}
			changed = nil
			_ = ranByHand(g, h)
			onto := e.Writes
			if len(onto) == 0 {
				onto = []string{n.Key()}
			}
			for _, key := range changed {
				wrote++
				if !slices.Contains(onto, key) {
					t.Errorf("%s writes onto %s, and says it writes onto %s", h.Name, key, strings.Join(onto, ", "))
				}
			}
		}
	}
	if wrote < 10 {
		t.Fatalf("the sensors wrote only %d times", wrote)
	}
}

func elementNamed(n thing, name string) *runstatus.Element {
	es := n.Elements()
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
	for _, n := range allKept[thing](loaded(a)) {
		for _, e := range n.Elements() {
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
	_ = ranByHand(a.graph, a.graph.permissionSystem().checker)
	reaching := judgedStatus(t, a, time.Now()).Reaching()
	if len(reaching) != 1 || reaching[0].Node != "permissions" || reaching[0].Health != runstatus.HealthAttention || reaching[0].Text != "can't check permissions: no child" {
		t.Fatalf("a check that couldn't run, with a permission missing that nothing needs: %+v", reaching)
	}
}

func TestATellingProblemGoneIsARecoveryWhateverIsOnlyShown(t *testing.T) {
	a := testApp(t)
	n := a.graph.dataFolder()
	var fails error
	keep := a.graph.actuator(n, does("try"), anyChange, fixAndRestart(), pace{}, func(*App) task { return task{do: func(context.Context) error { return fails }} })
	watch := n.streamsHeld()[0]
	watch.openLog(a.Layout, watch.Name)
	if err := watch.log().Failed("too many watches", time.Now()); err != nil {
		t.Fatal(err)
	}
	told := func(want ...string) {
		t.Helper()
		_ = ranByHand(a.graph, keep)
		var got []string
		for _, notice := range reporters.Told(judgedStatus(t, a, time.Now()), toldRed(a.graph)) {
			got = append(got, notice.Title)
			if err := a.graph.loop.submit(&reporting, Changes{Notifications: []Notification{{Notice: notice}}}); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("told %q, want %q", got, want)
		}
	}
	told()
	fails = errors.New("it broke")
	told("can't try: it broke")
	told()
	fails = nil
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
		for _, h := range a.graph.automation("backup").ownHooks() {
			if strings.HasPrefix(h.Name, "keep the state file") {
				_ = ranByHand(a.graph, h)
			}
		}
		s := judgedStatus(t, a, time.Now())
		if failing := problemSaying(s.Reaching(), "can't keep the state file") != nil; failing != blocked {
			t.Fatalf("blocked %t: %+v", blocked, s.Reaching())
		}
		if told := reporters.Told(s, toldRed(a.graph)); len(told) != 0 {
			t.Fatalf("blocked %t: told %+v", blocked, told)
		}
	}
}
