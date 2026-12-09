//go:build unix

package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestTurningAHookOnTrustsItsStream(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	stream := hookFiles(t, streams.DescriptionFile, "description: Calendar\nexecutable: ./watch\nmode: poll\ninterval: 30s\n"+
		"args: [--soon]\nsecrets:\n  - name: turnon-cal-token\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: turnon-cal, type: meeting.started}\n",
		"act", "cat\n")
	cliJSON[StreamChange](t, cfg, "streams", "add", "turnon-cal", "--from", stream)
	cliJSON[HookChange](t, cfg, "hooks", "add", "turnon-meet", "--from", program)

	list := cliJSON[[]HookInfo](t, cfg, "hooks", "list")
	if len(list) != 1 || !list[0].TurnOn {
		t.Fatalf("an off, untrusted hook doesn't need turning on: %+v", list)
	}
	review := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "turnon-meet", "--check")
	w := review.Stream
	if w == nil || w.Trusted || w.Untrusted != "not trusted yet" || w.Mode != "poll" || w.Description != "Calendar" ||
		w.Program == nil || w.Program.Checksum == "" || strings.Join(w.Program.Args, " ") != "--soon" ||
		len(w.Program.Secrets) != 1 || w.Program.Secrets[0].Stored {
		t.Fatalf("the review lacks what its stream runs: %+v %+v", w, w.Program)
	}
	if !slices.Equal(review.SignIns, []engine.SignInNeed{{Name: "turnon-cal", Kind: "stream"}}) {
		t.Fatalf("sign-ins: %v", review.SignIns)
	}
	if out, _ := cli(t, cfg, "hooks", "trust", "turnon-meet", "--check"); !strings.Contains(out, "trusting the hook trusts it too") ||
		!strings.Contains(out, "auth login turnon-cal") {
		t.Fatalf("the review in words: %s", out)
	}

	on := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "turnon-meet", "--yes", "--resume")
	if !on.Trusted || !on.Resumed || on.Stream == nil || !on.Stream.Trusted {
		t.Fatalf("turning it on: %+v %+v", on, on.Stream)
	}
	if got := cliJSON[StreamDetail](t, cfg, "streams", "show", "turnon-cal"); !got.Trusted {
		t.Fatal("its stream wasn't trusted with it")
	}
	if got := cliJSON[[]HookInfo](t, cfg, "hooks", "list"); got[0].TurnOn || strings.Contains(got[0].Problem, "trusted") {
		t.Fatalf("still needs turning on: %+v", got[0])
	}

	if _, err := cli(t, cfg, "streams", "update", "turnon-cal", "--from", hookFiles(t, streams.DescriptionFile,
		"executable: ./watch\nmode: poll\n", "watch", "echo changed\n")); err != nil {
		t.Fatal(err)
	}
	if got := cliJSON[[]HookInfo](t, cfg, "hooks", "list"); !got[0].TurnOn {
		t.Fatal("a hook whose stream changed doesn't need turning on")
	}
	changed := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "turnon-meet", "--check")
	if changed.Stream.Trusted || len(changed.Stream.Changes) == 0 || changed.Stream.Untrusted != "changed since it was trusted" {
		t.Fatalf("a changed stream: %+v", changed.Stream)
	}
	turnOnStep := func() *engine.SetupStep {
		for _, st := range cliJSON[engine.SetupOutput](t, cfg, "setup").Steps {
			if st.Step == engine.StepTurnOn && st.Subject == "turnon-meet" {
				return &st
			}
		}
		return nil
	}
	if st := turnOnStep(); st == nil || !st.Hook || st.Done || !strings.Contains(st.Status, "isn't trusted") ||
		!strings.Contains(strings.Join(st.Commands, "\n"), "hooks trust turnon-meet --yes --resume") {
		t.Fatalf("setup's step for a hook whose stream changed: %+v", st)
	}
	if again := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "turnon-meet", "--yes"); !again.Stream.Trusted {
		t.Fatalf("trusting a trusted hook left its stream untrusted: %+v", again.Stream)
	}
	if st := turnOnStep(); st != nil {
		t.Fatalf("a hook turned on is still a setup step: %+v", st)
	}

	missing := hookFiles(t, "lonely.prompt", "---\nautonomator.on: {stream: nowhere}\nautonomator.outcome: {done: I have my brief, nothingToDo: []}\n---\nHi\n", "", "")
	cliJSON[HookChange](t, cfg, "hooks", "add", "turnon-lonely", "--from", missing)
	lonely := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "turnon-lonely", "--yes", "--resume")
	if !lonely.Trusted || lonely.Stream == nil || lonely.Stream.Trusted || lonely.Stream.Program != nil {
		t.Fatalf("a hook with no stream: %+v %+v", lonely, lonely.Stream)
	}
}

func TestTurningRoutinesOn(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	desc := programSource(t, "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\nsecrets:\n  - name: turnon-api\n", "true\n")
	cliJSON[RoutineChange](t, cfg, "routines", "create", "turnon-backup", "--kind", "program", "--from", desc)
	row := func() RoutineInfo {
		for _, r := range cliJSON[[]RoutineInfo](t, cfg, "routines", "list") {
			if r.Name == "turnon-backup" {
				return r
			}
		}
		t.Fatal("not listed")
		return RoutineInfo{}
	}
	if !row().TurnOn {
		t.Fatal("a paused, untrusted program doesn't need turning on")
	}
	review := cliJSON[TrustOutput](t, cfg, "routines", "trust", "turnon-backup", "--check")
	if !slices.Equal(review.SignIns, []engine.SignInNeed{{Name: "turnon-backup", Kind: "program"}}) || review.Stream != nil {
		t.Fatalf("%+v", review)
	}
	cliJSON[TrustOutput](t, cfg, "routines", "trust", "turnon-backup", "--yes")
	if !row().TurnOn {
		t.Fatal("a trusted program paused with a schedule doesn't need turning on")
	}
	if on := cliJSON[TrustOutput](t, cfg, "routines", "trust", "turnon-backup", "--yes", "--resume"); !on.Resumed {
		t.Fatalf("%+v", on)
	}
	if row().TurnOn {
		t.Fatal("a trusted program on its schedule still needs turning on")
	}
}

func TestSetupListsWhatIsntTrustedOnOrOff(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	step := func(name string) *engine.SetupStep {
		for _, st := range cliJSON[engine.SetupOutput](t, cfg, "setup").Steps {
			if st.Step == engine.StepTurnOn && st.Subject == name {
				return &st
			}
		}
		return nil
	}
	waits := func(name string) bool { st := step(name); return st != nil && !st.Done && !st.Optional }

	stream := hookFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: poll\n", "watch", "true\n")
	cliJSON[StreamChange](t, cfg, "streams", "add", "setup-replies", "--from", stream)
	hook := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: setup-replies}\n", "act", "cat\n")
	cliJSON[HookChange](t, cfg, "hooks", "add", "setup-notify", "--from", hook)
	if st := step("setup-notify"); !waits("setup-notify") || !st.Hook || !strings.Contains(st.Status, "its stream setup-replies isn't trusted") {
		t.Fatalf("a hook added off and untrusted: %+v", st)
	}
	cliJSON[TrustOutput](t, cfg, "hooks", "trust", "setup-notify", "--yes", "--resume")
	cliJSON[HookChange](t, cfg, "hooks", "pause", "setup-notify")
	if st := step("setup-notify"); st != nil {
		t.Fatalf("a trusted, paused hook is a setup step: %+v", st)
	}
	if _, err := cli(t, cfg, "streams", "update", "setup-replies", "--from", hookFiles(t, streams.DescriptionFile,
		"executable: ./watch\nmode: poll\n", "watch", "echo changed\n")); err != nil {
		t.Fatal(err)
	}
	if st := step("setup-notify"); !waits("setup-notify") || strings.Contains(st.Status, "it isn't trusted") {
		t.Fatalf("a paused hook whose stream changed: %+v", st)
	}

	desc := programSource(t, "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n")
	cliJSON[RoutineChange](t, cfg, "routines", "create", "setup-backup", "--kind", "program", "--from", desc)
	if !waits("setup-backup") {
		t.Fatalf("a routine added off and untrusted: %+v", step("setup-backup"))
	}
	cliJSON[TrustOutput](t, cfg, "routines", "trust", "setup-backup", "--yes", "--resume")
	cliJSON[RoutineChange](t, cfg, "routines", "pause", "setup-backup")
	if waits("setup-backup") {
		t.Fatalf("a trusted, paused routine keeps setup unfinished: %+v", step("setup-backup"))
	}
}
