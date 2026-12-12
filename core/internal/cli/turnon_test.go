//go:build unix

package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestTurningARoutineOnEventsOnTrustsItsStream(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	stream := routineFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: poll\ninterval: 30s\nsecrets:\n  - name: turnon-cal-token\n", "watch", "true\n")
	program := routineFiles(t, routines.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: turnon-cal}\n", "act", "cat\n")
	cliJSON[Change](t, cfg, "streams", "add", "turnon-cal", "--from", stream)
	cliJSON[Change](t, cfg, "routines", "add", "turnon-meet", "--from", program)
	turnOn := func() bool {
		return cliJSON[[]engine.RoutineView](t, cfg, "routines", "list")[0].Actions.Has("turn-on")
	}
	step := func() engine.SetupStep { return setupStep(t, cfg, engine.StepTurnOn, "turnon-meet") }
	if !turnOn() || step().Step == "" {
		t.Fatal("an off, untrusted hook doesn't need turning on")
	}
	review := cliJSON[engine.RoutineView](t, cfg, "routines", "trust", "turnon-meet", "--check")
	streamRows, signIns := rowsCalled(review.Dependencies, "stream"), rowsCalled(review.Dependencies, "sign-in")
	if len(streamRows) != 1 || !streamRows[0].TrustedToo || streamRows[0].Stream.Trusted || streamRows[0].Stream.Program.Checksum == "" ||
		len(signIns) != 1 || signIns[0].SignIn.SignedIn || signIns[0].SignIn.Fix != "autono auth login turnon-cal" {
		t.Fatalf("the review lacks what its stream runs: %+v", review)
	}
	if on := cliJSON[engine.RoutineView](t, cfg, "routines", "trust", "turnon-meet", "--yes", "--resume"); !on.Resumed || !rowsCalled(on.Dependencies, "stream")[0].Stream.Trusted {
		t.Fatalf("turning it on: %+v", on)
	}
	if turnOn() || !cliJSON[engine.StreamView](t, cfg, "streams", "show", "turnon-cal").Trusted {
		t.Fatal("its stream wasn't trusted with it")
	}
	cliJSON[Change](t, cfg, "routines", "pause", "turnon-meet")
	if st := step(); st.Step != "" {
		t.Fatalf("a trusted, paused hook is a setup step: %+v", st)
	}
	changed := routineFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: poll\n", "watch", "echo changed\n")
	mustCLI(t, cfg, "streams", "update", "turnon-cal", "--from", changed)
	if st := step(); !turnOn() || st.Step == "" || st.Done || !strings.Contains(strings.Join(st.Commands, "\n"), "routines trust turnon-meet --yes --resume") {
		t.Fatalf("a hook whose stream changed: %+v", st)
	}
}

func TestTurningRoutinesOn(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	desc := programSource(t, "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n")
	cliJSON[Change](t, cfg, "routines", "add", "turnon-backup", "--from", desc)
	turnOn := func() bool {
		return cliJSON[[]engine.RoutineView](t, cfg, "routines", "list")[0].Actions.Has("turn-on")
	}
	if !turnOn() {
		t.Fatal("a paused, untrusted program doesn't need turning on")
	}
	cliJSON[engine.RoutineView](t, cfg, "routines", "trust", "turnon-backup", "--yes")
	if !turnOn() {
		t.Fatal("a trusted program paused with a schedule doesn't need turning on")
	}
	if on := cliJSON[engine.RoutineView](t, cfg, "routines", "trust", "turnon-backup", "--yes", "--resume"); !on.Resumed || turnOn() {
		t.Fatalf("turned on, yet: %+v", on)
	}
}

func TestPermissionsInTheCLI(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	stream := routineFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: live\npermissions: [input-monitoring]\n", "watch", "sleep 60\n")
	program := routineFiles(t, routines.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: perm-keys}\npermissions: [accessibility]\n", "act", "cat\n")
	cliJSON[Change](t, cfg, "streams", "add", "perm-keys", "--from", stream)
	cliJSON[Change](t, cfg, "routines", "add", "perm-click", "--from", program)
	cliSays(t, cfg, "not checked yet", "routines", "trust", "perm-click", "--check")
	review := cliJSON[engine.RoutineView](t, cfg, "routines", "trust", "perm-click", "--check")
	asked := rowsCalled(review.Dependencies, "permission")
	if len(asked) != 2 || asked[1].Name != "input-monitoring" || asked[1].By[0] != "its stream perm-keys" ||
		asked[0].Permission.State != permissions.NotChecked {
		t.Fatalf("the review's permissions: %+v", asked)
	}
	if err := permissions.Update(a.Layout.Permissions(), func(s *permissions.State) {
		s.CheckedAt = time.Now()
		s.Permissions = map[string]permissions.Status{"input-monitoring": permissions.Missing, "accessibility": permissions.Granted}
	}); err != nil {
		t.Fatal(err)
	}
	cliJSON[engine.RoutineView](t, cfg, "routines", "trust", "perm-click", "--yes", "--resume")
	cliFails(t, cfg, "its stream perm-keys needs the Input Monitoring permission", "doctor", "--json")
	list := cliJSON[engine.PermissionReport](t, cfg, "permissions", "list")
	im := list.Permissions[0]
	if len(list.Permissions) != 2 || im.Permission != "input-monitoring" || len(im.Dependents) != 2 {
		t.Fatalf("the list: %+v", list)
	}
	asks := strings.Contains(im.Fix, "permissions request")
	if st := setupStep(t, cfg, engine.StepPermission, "input-monitoring"); st.Done || !strings.Contains(st.Status, "perm-click") ||
		slices.Contains(st.Commands, "autono permissions request input-monitoring") != asks {
		t.Fatalf("a missing permission isn't a setup step that grants it where the OS asks (%v): %+v", asks, st)
	}
	if st := setupStep(t, cfg, engine.StepRoutine, "perm-click"); st.Step != "" {
		t.Fatalf("the routine needing it is a setup step of its own too: %+v", st)
	}
	if req := cliJSON[engine.PermissionRequest](t, cfg, "permissions", "request", "input-monitoring"); req.Asked || !strings.Contains(req.Why, "scheduler isn't running") {
		t.Fatalf("a request without the scheduler: %+v", req)
	}
	cliFails(t, cfg, "unknown permission", "permissions", "request", "keyboard")
}
