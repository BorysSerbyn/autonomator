package cli

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestTrust(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"old": "queue"}, nil)
	cfg := a.Layout.Config()
	withNotesServer(t, cfg)
	enginetest.Daemon(t, cfg)
	src := func(tools string) string {
		return "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.servers: [notes]\nautonomator.schedule: \"0 9 * * *\"\ntools: [" + tools + "]\n---\nGo. {{> memories}}\n"
	}
	mustCLI(t, cfg, "routines", "create", "fresh", "--source", src("list_notes"))
	run := func(name string, dry bool) error {
		a := enginetest.Load(t, cfg)
		_, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: name, DryRun: dry}, io.Discard)
		return err
	}
	if err := run("old", false); err != nil {
		t.Fatalf("a routine from before trust existed was stopped: %v", err)
	}
	if err := run("fresh", false); err == nil || !strings.Contains(err.Error(), "not trusted yet") {
		t.Fatalf("an untrusted routine ran for real: %v", err)
	}
	cliFails(t, cfg, "trusting is your decision", "routines", "trust", "fresh")
	cliSays(t, cfg, "fresh can reach", "routines", "trust", "fresh", "--check")
	cliSays(t, cfg, "Trusted fresh", "routines", "trust", "fresh", "--yes")
	mustCLI(t, cfg, "routines", "update", "fresh", "--source", strings.Replace(src("list_notes"), "Go.", "Go now.", 1))
	if err := run("fresh", false); err != nil && strings.Contains(err.Error(), "trusted") {
		t.Fatalf("a prompt edit took the trust away: %v", err)
	}
	mustCLI(t, cfg, "routines", "update", "fresh", "--source", src("list_notes, notify_me"))
	if err := run("fresh", false); err == nil || !strings.Contains(err.Error(), "adds tool notify_me") {
		t.Fatalf("a new tool kept the trust: %v", err)
	}
	if out, _ := cli(t, cfg, "routines", "list", "--json"); !strings.Contains(out, `"text": "fresh isn't trusted (changed since you trusted it (adds tool notify_me))`) {
		t.Fatalf("automations list: %s", out)
	}
	_, _ = cli(t, cfg, "routines", "trust", "fresh", "--yes")
	_, _ = cli(t, cfg, "routines", "delete", "fresh")
	_, _ = cli(t, cfg, "routines", "create", "fresh", "--source", src("list_notes"))
	if err := run("fresh", false); err == nil || !strings.Contains(err.Error(), "not trusted yet") {
		t.Fatalf("a re-created routine inherited trust: %v", err)
	}
}

func TestDoctor(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"ok": "queue"}, nil)
	cfg := a.Layout.Config()
	withNotesServer(t, cfg)
	enginetest.Daemon(t, cfg)
	_, _ = cli(t, cfg, "routines", "create", "new", "--source", "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.servers: [notes]\ntools: [list_notes]\n---\nGo.")
	_, _ = cli(t, cfg, "routines", "resume", "new")
	enginetest.WritePrompt(t, a.Layout.Automations(), "old", "---\nautonomator.schedule: \"0 9 * * *\"\n---\nGo. {{> memories}}\n")
	out, err := cli(t, cfg, "doctor", "--json")
	if err == nil {
		t.Fatal("doctor passed with problems")
	}
	for _, want := range []string{`"fix": "autono automations trust new"`, `"routine": "old"`, `"health": "attention"`} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor lacks %s:\n%s", want, out)
		}
	}
	cliSays(t, cfg, "warning: old: it declares no autonomator.outcome", "routines", "check", "old")
	cliFails(t, cfg, "", "routines", "pause", "nope")
}
