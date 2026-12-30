//go:build unix

package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestTurningARoutineOnEventsOnTrustsItsStream(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	stream := routineFiles(t, streams.File, "executable: ./watch\nmode: poll\ninterval: 30s\nsecrets:\n  - name: turnon-cal-token\n", "watch", "true\n")
	program := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: turnon-cal}\n", "act", "cat\n")
	cliJSON[Change](t, cfg, "streams", "add", "turnon-cal", "--from", stream)
	cliJSON[Change](t, cfg, "hooks", "add", "turnon-meet", "--from", program)
	turnOn := func() bool {
		return cliJSON[[]views.HookView](t, cfg, "hooks", "list")[0].Actions.Has("turn-on")
	}
	step := func() *views.SetupProblem { return setupAbout(t, cfg, "turnon-meet") }
	if !turnOn() || !hasAction(step(), "trust") {
		t.Fatalf("an off, untrusted hook doesn't need turning on: %+v", step())
	}
	review := cliJSON[views.HookView](t, cfg, "hooks", "trust", "turnon-meet", "--check")
	streamRows, signIns := rowsCalled(review.Dependencies, "stream"), rowsCalled(review.Dependencies, "sign-in")
	if len(streamRows) != 1 || !streamRows[0].TrustedToo || streamRows[0].Stream.Trusted || streamRows[0].Stream.Program.Checksum == "" ||
		len(signIns) != 1 || signIns[0].SignIn.SignedIn || signIns[0].SignIn.Fix != "autono auth login turnon-cal" {
		t.Fatalf("the review lacks what its stream runs: %+v", review)
	}
	if left := review.Review.Unmet; len(left) != 1 || left[0].Fix != "autono auth login turnon-cal" {
		t.Fatalf("the sign-in its untrusted stream lacks isn't all that's left: %+v", left)
	}
	if i := slices.IndexFunc(review.Actions, func(a views.Action) bool { return a.Name == "turn-on" }); i < 0 || !review.Actions[i].Review {
		t.Fatalf("turning it on, which trusts its stream too, asks for no review: %+v", review.Actions)
	}
	if on := cliJSON[views.HookView](t, cfg, "hooks", "trust", "turnon-meet", "--yes", "--resume"); !on.Resumed || !rowsCalled(on.Dependencies, "stream")[0].Stream.Trusted {
		t.Fatalf("turning it on: %+v", on)
	}
	if turnOn() || !cliJSON[views.StreamView](t, cfg, "streams", "show", "turnon-cal").Trusted {
		t.Fatal("its stream wasn't trusted with it")
	}
	cliJSON[Change](t, cfg, "hooks", "pause", "turnon-meet")
	if p := step(); p != nil {
		t.Fatalf("a trusted, paused hook is a setup problem: %+v", p)
	}
	changed := routineFiles(t, streams.File, "executable: ./watch\nmode: poll\n", "watch", "echo changed\n")
	mustCLI(t, cfg, "streams", "update", "turnon-cal", "--from", changed)
	if p := step(); !turnOn() || p != nil {
		t.Fatalf("a paused hook whose stream changed: %+v", p)
	}
	mustCLI(t, cfg, "hooks", "resume", "turnon-meet")
	if p := setupAbout(t, cfg, "turnon-cal"); !hasAction(p, "trust", "streams", "trust", "turnon-cal", "--yes") || p.Hook != "turnon-meet" || !p.Review {
		t.Fatalf("a hook on whose stream changed: %+v", p)
	}
}

func TestTurningRoutinesOn(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	desc := programSource(t, "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n")
	cliJSON[Change](t, cfg, "routines", "add", "turnon-backup", "--from", desc)
	turnOn := func() bool {
		return cliJSON[[]views.HookView](t, cfg, "routines", "list")[0].Actions.Has("turn-on")
	}
	if !turnOn() {
		t.Fatal("a paused, untrusted program doesn't need turning on")
	}
	cliJSON[views.HookView](t, cfg, "routines", "trust", "turnon-backup", "--yes")
	if !turnOn() {
		t.Fatal("a trusted program paused with a schedule doesn't need turning on")
	}
	if on := cliJSON[views.HookView](t, cfg, "routines", "trust", "turnon-backup", "--yes", "--resume"); !on.Resumed || turnOn() {
		t.Fatalf("turned on, yet: %+v", on)
	}
}

func TestPermissionsInTheCLI(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	osAnswers(t, map[string]permissions.Status{"input-monitoring": permissions.Missing, "accessibility": permissions.Granted})
	stop := enginetest.Daemon(t, cfg)
	stream := routineFiles(t, streams.File, "executable: ./watch\nmode: live\npermissions: [input-monitoring]\n", "watch", "sleep 60\n")
	program := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: perm-keys}\npermissions: [accessibility]\n", "act", "cat\n")
	cliJSON[Change](t, cfg, "streams", "add", "perm-keys", "--from", stream)
	cliJSON[Change](t, cfg, "hooks", "add", "perm-click", "--from", program)
	var asked []views.DependencyRow
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		asked = rowsCalled(cliJSON[views.HookView](t, cfg, "hooks", "trust", "perm-click", "--check").Dependencies, "permission")
		if len(asked) == 2 && asked[0].Permission.State != permissions.NotChecked {
			break
		}
	}
	if len(asked) != 2 || asked[1].Name != "input-monitoring" || asked[1].By[0] != "its stream perm-keys" ||
		asked[0].Permission.State != permissions.Granted || asked[1].Permission.State != permissions.Missing {
		t.Fatalf("the review's permissions: %+v", asked)
	}
	cliJSON[views.HookView](t, cfg, "hooks", "trust", "perm-click", "--yes", "--resume")
	list := cliJSON[views.PermissionReport](t, cfg, "permissions", "list")
	im := list.Permissions[0]
	if len(list.Permissions) != 2 || im.Permission != "input-monitoring" || len(im.Dependents) != 2 {
		t.Fatalf("the list: %+v", list)
	}
	asks := strings.Contains(im.Fix, "permissions request")
	if p := setupAbout(t, cfg, "permission isn't allowed"); p == nil || hasAction(p, "allow", "permissions", "request", "input-monitoring") != asks {
		t.Fatalf("a missing permission isn't a setup problem that grants it where the OS asks (%v): %+v", asks, p)
	}
	if p := setupAbout(t, cfg, "perm-click"); p != nil {
		t.Fatalf("the routine needing it is a setup problem of its own too: %+v", p)
	}
	cliFails(t, cfg, "unknown permission", "permissions", "request", "keyboard")
	stop()
	cliFails(t, cfg, "daemon isn't running", "permissions", "request", "input-monitoring")
}
