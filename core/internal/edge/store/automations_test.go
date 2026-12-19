//go:build unix

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const onEvents = "description: Opens Meet\nexecutable: ./act\nwrites: false\non: {stream: calendar, type: meeting.started}\nstaleness: 2m\nrate: 5\n"

const promptOnEvents = "---\ndescription: Triage\nautonomator.on: {stream: inbox, type: email.received}\nautonomator.batch: true\nautonomator.rate: 10\nautonomator.outcome: {done: I know which emails need me, nothingToDo: []}\n---\nLook at {{event.data.subject}}.\n"

func settingsOf(r hooks.Definition, prefix string) map[string]any {
	keys := map[string]any{}
	for _, s := range r.SettingsAt(prefix) {
		keys[strings.TrimPrefix(s.Key, prefix)] = s.Default
	}
	return keys
}

func TestTheTriggerAndActionSayWhatSettingsItHas(t *testing.T) {
	r, err := Parse("open-meet", "hook.yaml", onEvents)
	if err != nil {
		t.Fatal(err)
	}
	if r.Program == nil || r.Prompt != nil || r.On == nil || r.On.Stream != "calendar" || r.On.Type != "meeting.started" {
		t.Fatalf("%+v", r)
	}
	keys := settingsOf(r, "routines.open-meet.")
	if keys["staleness"] != "2m" || keys["rate"] != 5 || keys["enabled"] != true {
		t.Fatalf("settings: %v", keys)
	}
	for _, none := range []string{"effort", "schedule"} {
		if _, ok := keys[none]; ok {
			t.Errorf("a program on events has %s", none)
		}
	}

	r, err = Parse("triage", "x.prompt", promptOnEvents)
	if err != nil {
		t.Fatal(err)
	}
	if r.Prompt == nil || !r.Batch || r.On.Stream != "inbox" {
		t.Fatalf("%+v", r)
	}
	if keys := settingsOf(r, ""); keys["rate"] != 10 || keys["effort"] != "default" || keys["staleness"] != "10m" {
		t.Fatalf("settings: %v", keys)
	}
	if r, err := Parse("triage", "x.prompt", "---\nautonomator.on.stream: inbox\n---\nGo."); err != nil || r.On.Stream != "inbox" || r.On.Type != "" {
		t.Fatalf("dotted on: %+v %v", r, err)
	}
	if r, err := Parse("triage", "x.prompt", "---\nautonomator.on.stream: inbox\nautonomator.expect.schedule: \"0 9 * * *\"\nautonomator.expect.grace: 1h\n---\nGo."); err != nil || r.Expect == nil || r.Expect.Schedule != "0 9 * * *" || r.Expect.Grace != "1h" {
		t.Fatalf("dotted expect: %+v %v", r, err)
	}

	scheduled, err := Parse("standup", "x.prompt", "---\nautonomator.schedule: \"15 9 * * 1-5\"\nautonomator.timeout: 5m\nautonomator.parameters:\n  - {name: lookback, type: duration, default: 72h}\n---\nGo.")
	if err != nil {
		t.Fatal(err)
	}
	keys = settingsOf(scheduled, "")
	if keys["schedule"] != "15 9 * * 1-5" || keys["staleness"] != "1h" || keys["timeout"] != "5m" || keys["params.lookback"] != "72h" {
		t.Fatalf("on a schedule: %v", keys)
	}
	manual, _ := Parse("adhoc", "x.prompt", "---\ndescription: by hand\n---\nGo.")
	if keys := settingsOf(manual, ""); keys["schedule"] != nil || keys["staleness"] != "1h" || keys["enabled"] != true {
		t.Fatalf("by hand: %v", keys)
	}
	if !(hooks.On{Stream: "w"}).Matches("anything") || (hooks.On{Stream: "w", Type: "a"}).Matches("b") {
		t.Fatal("matching")
	}
}

func TestParseRefuses(t *testing.T) {
	for name, c := range map[string]struct{ path, src, want string }{
		"no writes":            {"hook.yaml", "executable: ./act\non: {stream: w}\n", "writes is required"},
		"batch for programs":   {"hook.yaml", "executable: ./act\nwrites: false\non: {stream: w}\nbatch: true\n", "batch is for a prompt"},
		"both triggers":        {"hook.yaml", "executable: ./act\nwrites: false\non: {stream: w}\nschedule: \"0 9 * * *\"\n", "not both"},
		"rate on a schedule":   {"hook.yaml", "executable: ./act\nwrites: false\nrate: 3\n", "rate is for a hook"},
		"staleness alone":      {"hook.yaml", "executable: ./act\nwrites: false\nstaleness: 1h\n", "staleness needs schedule"},
		"bad cron":             {"hook.yaml", "executable: ./act\nwrites: false\nschedule: every day\n", "cron"},
		"stop-grace":           {"hook.yaml", "executable: ./act\nwrites: false\nstop-grace: 11m\n", "stop-grace"},
		"prompt both":          {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.schedule: \"0 9 * * *\"\n---\nGo.", "not both"},
		"prompt batch":         {"x.prompt", "---\nautonomator.batch: true\n---\nGo.", "batch is for a hook"},
		"prompt parameters":    {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.parameters:\n  - {name: x, type: string}\n---\nGo.", "parameters"},
		"prompt effort":        {"x.prompt", "---\nautonomator.effort: extreme\n---\nGo.", "effort"},
		"expect on a schedule": {"hook.yaml", "executable: ./act\nwrites: false\nschedule: \"0 9 * * *\"\nexpect: {schedule: \"0 9 * * *\", grace: 1h}\n", "expect is for a hook"},
		"expect without grace": {"hook.yaml", "executable: ./act\nwrites: false\non: {stream: w}\nexpect: {schedule: \"0 9 * * *\"}\n", "expect needs schedule"},
		"expect bad cron":      {"hook.yaml", "executable: ./act\nwrites: false\non: {stream: w}\nexpect: {schedule: daily, grace: 1h}\n", "expect.schedule"},
		"prompt expect grace":  {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.expect: {schedule: \"0 9 * * *\", grace: soon}\n---\nGo.", "expect.grace"},
	} {
		if _, err := Parse("r", c.path, c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (want %q)", name, err, c.want)
		}
	}
}

func source(t *testing.T, desc, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prog"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hook.yaml")
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAProgramIsCopiedIntoItsFolder(t *testing.T) {
	store := Automations{Dir: filepath.Join(t.TempDir(), "automations")}
	desc := source(t, "executable: ./prog\nwrites: true\nschedule: \"0 9 * * *\"\nsecrets:\n  - name: api-token\n", "echo original\n")
	r, err := store.Add("hello", desc, false)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Program
	if filepath.Dir(p.Executable) != filepath.Join(store.Programs(), "hello") || r.Path() != filepath.Join(store.Programs(), "hello", ProgramFile) {
		t.Fatalf("runs %s (%s), not its copy", p.Executable, r.Path())
	}
	if !p.Writes || p.Secrets[0].Env != "API_TOKEN" || p.StopGrace != 5*time.Second {
		t.Fatalf("%+v", p)
	}
	before, _ := programs.Checksum(p.Executable)
	if err := os.WriteFile(filepath.Join(filepath.Dir(desc), "prog"), []byte("#!/bin/sh\necho swapped\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if after, _ := programs.Checksum(p.Executable); after != before {
		t.Fatal("the copy changed with the original")
	}
	if _, err := store.Add("hello", desc, false); err == nil {
		t.Fatal("added over an existing routine")
	}
	if _, err := store.Add("other", desc, true); err == nil {
		t.Fatal("updated a routine that doesn't exist")
	}
	if r, err = store.Add("hello", desc, true); err != nil {
		t.Fatal(err)
	}
	if after, _ := programs.Checksum(r.Program.Executable); after == before {
		t.Fatal("an update didn't copy the new executable")
	}
	if _, err := store.Delete("hello"); err != nil || store.taken("hello") {
		t.Fatalf("delete: %v", err)
	}

	bad := source(t, "executable: ./prog\nwrites: false\n", "true\n")
	_ = os.Chmod(filepath.Join(filepath.Dir(bad), "prog"), 0o644)
	if _, err := store.Add("x", bad, false); err == nil || !strings.Contains(err.Error(), "chmod") {
		t.Fatalf("added a file that can't run: %v", err)
	}
	if _, err := store.Add("x", source(t, "executable: ./nothing\nwrites: false\n", "true\n"), false); err == nil {
		t.Fatal("added a missing executable")
	}
	if store.taken("x") {
		t.Fatal("a failed add left a routine behind")
	}
}

func TestAPromptNeedsAnOutcomeContractToBeAdded(t *testing.T) {
	store := Automations{Dir: filepath.Join(t.TempDir(), "automations")}
	if _, err := store.Write("bare", "x.prompt", []byte("---\nautonomator.on: {stream: inbox}\n---\nGo.\n"), false); err == nil || !strings.Contains(err.Error(), "outcome") {
		t.Fatalf("added a prompt without a contract: %v", err)
	}
	if err := os.MkdirAll(store.Prompts(), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(store.Prompts(), "bare.prompt"), []byte("---\nautonomator.on: {stream: inbox}\n---\nGo.\n"), 0o600)
	set, err := store.Load()
	if err != nil || len(set.Hooks) != 1 || len(set.Broken) != 0 || set.Hooks[0].Prompt.Outcome.Declared() {
		t.Fatalf("an older prompt without a contract: %+v %v", set, err)
	}
	r, err := store.Write("ok", "x.prompt", []byte("---\nautonomator.on: {stream: inbox}\nautonomator.outcome: {done: d, nothingToDo: []}\n---\nGo.\n"), false)
	if err != nil || r.Path() != filepath.Join(store.Prompts(), "ok.prompt") || r.On == nil {
		t.Fatalf("written: %+v %v", r, err)
	}
}
