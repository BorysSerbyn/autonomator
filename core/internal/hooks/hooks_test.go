//go:build unix

package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const programHook = "description: Opens Meet\nexecutable: ./act\nwrites: false\non: {stream: calendar, type: meeting.started}\nstaleness: 2m\nrate: 5\n"

const promptHook = "---\ndescription: Triage\nautonomator.on: {stream: inbox, type: email.received}\nautonomator.batch: true\nautonomator.rate: 10\nautonomator.outcome: {done: I know which emails need me, nothingToDo: []}\n---\nLook at {{event.data.subject}}.\n"

func TestParse(t *testing.T) {
	h, err := Parse("open-meet", DescriptionFile, programHook)
	if err != nil {
		t.Fatal(err)
	}
	if h.Program == nil || h.Prompt != nil || h.On.Stream != "calendar" || h.On.Type != "meeting.started" || h.Program.Kind != programs.KindHook {
		t.Fatalf("%+v", h)
	}
	keys := map[string]any{}
	for _, s := range h.Settings() {
		keys[s.Key] = s.Default
	}
	if keys["hooks.open-meet.staleness"] != "2m" || keys["hooks.open-meet.rate"] != 5 || keys["hooks.open-meet.enabled"] != true {
		t.Fatalf("settings: %v", keys)
	}
	if _, ok := keys["hooks.open-meet.effort"]; ok {
		t.Fatal("a program hook has an LLM setting")
	}

	h, err = Parse("triage", "triage.prompt", promptHook)
	if err != nil {
		t.Fatal(err)
	}
	if h.Prompt == nil || !h.Prompt.Hook || !h.Batch || h.On.Stream != "inbox" {
		t.Fatalf("%+v", h)
	}
	keys = map[string]any{}
	for _, s := range h.Settings() {
		keys[s.Key] = s.Default
	}
	if keys["hooks.triage.rate"] != 10 || keys["hooks.triage.effort"] != "default" {
		t.Fatalf("settings: %v", keys)
	}
	if _, ok := keys["hooks.triage.schedule"]; ok {
		t.Fatal("a hook has a schedule setting")
	}
	if h, err := Parse("triage", "x.prompt", "---\nautonomator.on.stream: inbox\n---\nGo."); err != nil || h.On.Stream != "inbox" || h.On.Type != "" {
		t.Fatalf("dotted on: %+v %v", h, err)
	}
	if h, err := Parse("triage", "x.prompt", "---\nautonomator.on: {watcher: inbox}\n---\nGo."); err != nil || h.On.Stream != "inbox" || h.On.Watcher != "" {
		t.Fatalf("on by its former name: %+v %v", h.On, err)
	}
	if !(On{Stream: "w"}).Matches("anything") || (On{Stream: "w", Type: "a"}).Matches("b") {
		t.Fatal("matching")
	}
}

func TestParsePermissions(t *testing.T) {
	h, err := Parse("h", DescriptionFile, "executable: ./act\nwrites: false\non: {stream: w}\npermissions: [accessibility]\n")
	if err != nil || strings.Join(h.Program.Permissions, ",") != "accessibility" {
		t.Fatalf("%+v %v", h.Program, err)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, c := range map[string]struct{ path, src, want string }{
		"no on":              {DescriptionFile, "executable: ./act\nwrites: false\n", "on is required"},
		"no writes":          {DescriptionFile, "executable: ./act\non: {stream: w}\n", "writes is required"},
		"a schedule":         {DescriptionFile, "executable: ./act\nwrites: false\non: {stream: w}\nschedule: \"0 9 * * *\"\n", "schedule"},
		"batch for programs": {DescriptionFile, "executable: ./act\nwrites: false\non: {stream: w}\nbatch: true\n", "batch is for an LLM hook"},
		"a bad type":         {DescriptionFile, "executable: ./act\nwrites: false\non: {stream: w, type: \"a b\"}\n", "on.type"},
		"a bad rate":         {DescriptionFile, "executable: ./act\nwrites: false\non: {stream: w}\nrate: 0\n", "rate"},
		"prompt without on":  {"x.prompt", "---\ndescription: x\n---\nGo.", "autonomator.on is required"},
		"prompt schedule":    {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.schedule: \"0 9 * * *\"\n---\nGo.", "no autonomator.schedule"},
		"prompt parameters":  {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.parameters: [{name: x, type: string}]\n---\nGo.", "unknown field"},
		"prompt bad on":      {"x.prompt", "---\nautonomator.on: {stream: w, when: now}\n---\nGo.", "unknown field"},
		"prompt bad batch":   {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.batch: often\n---\nGo.", "batch"},
		"a bad permission":   {DescriptionFile, "executable: ./act\nwrites: false\non: {stream: w}\npermissions: [keys]\n", `unknown permission "keys"`},
		"neither kind":       {"hook.txt", "Go.", "can't tell"},
		"two streams":        {DescriptionFile, "executable: ./act\nwrites: false\non: {stream: a, watcher: b}\n", "name two streams"},
		"prompt permissions": {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.permissions: [notifications]\n---\nGo.", "has no autonomator.permissions"},
	} {
		if _, err := Parse("h", c.path, c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (want %q)", name, err, c.want)
		}
	}
}

func TestAddLoadDelete(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "act"), []byte("#!/bin/sh\ntrue\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	desc := filepath.Join(src, DescriptionFile)
	prompt := filepath.Join(src, "triage.prompt")
	_ = os.WriteFile(desc, []byte(programHook), 0o600)
	_ = os.WriteFile(prompt, []byte(promptHook), 0o600)
	store := filepath.Join(t.TempDir(), "hooks")
	if _, err := In(store).Add("open-meet", desc, false); err != nil {
		t.Fatal(err)
	}
	if _, err := In(store).Add("triage", prompt, false); err != nil {
		t.Fatal(err)
	}
	if _, err := In(store).Add("triage", prompt, false); err == nil {
		t.Fatal("added a hook twice")
	}
	set, err := In(store).Load()
	if err != nil || len(set.Items) != 2 || len(set.Errors) != 0 {
		t.Fatalf("%+v %v", set, err)
	}
	if p := set.Items[0].Program; p == nil || filepath.Dir(p.Executable) != filepath.Join(store, "open-meet") {
		t.Fatalf("the program hook's copy: %+v", set.Items[0])
	}
	if set.Items[1].Path != filepath.Join(store, "triage", PromptFile) {
		t.Fatalf("the prompt's copy: %s", set.Items[1].Path)
	}
	if path, err := In(store).Delete("triage"); err != nil || !strings.HasSuffix(path, PromptFile) || In(store).Exists("triage") {
		t.Fatalf("delete: %s %v", path, err)
	}
}

func TestAddRequiresAnOutcomeContract(t *testing.T) {
	src := t.TempDir()
	bare := filepath.Join(src, "bare.prompt")
	_ = os.WriteFile(bare, []byte("---\nautonomator.on: {stream: inbox}\n---\nGo.\n"), 0o600)
	store := filepath.Join(t.TempDir(), "hooks")
	if _, err := In(store).Add("bare", bare, false); err == nil || !strings.Contains(err.Error(), "outcome") {
		t.Fatalf("added an LLM hook without a contract: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(store, "bare"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(store, "bare", PromptFile), []byte("---\nautonomator.on: {stream: inbox}\n---\nGo.\n"), 0o600)
	set, err := In(store).Load()
	if err != nil || len(set.Items) != 1 || len(set.Errors) != 0 || set.Items[0].Prompt.Outcome.Declared() {
		t.Fatalf("an older hook without a contract: %+v %v", set, err)
	}
}
