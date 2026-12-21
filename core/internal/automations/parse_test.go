package automations

import (
	"strings"
	"testing"
)

const onEvents = "description: Opens Meet\nexecutable: ./act\nwrites: false\non: {stream: calendar, type: meeting.started}\nstaleness: 2m\nrate: 5\n"

const promptOnEvents = "---\ndescription: Triage\nautonomator.on: {stream: inbox, type: email.received}\nautonomator.batch: true\nautonomator.rate: 10\nautonomator.outcome: {done: I know which emails need me, nothingToDo: []}\n---\nLook at {{event.data.subject}}.\n"

func settingsOf(r Definition, prefix string) map[string]any {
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
	if !(On{Stream: "w"}).Matches("anything") || (On{Stream: "w", Type: "a"}).Matches("b") {
		t.Fatal("matching")
	}
}

func TestParseRefuses(t *testing.T) {
	for name, c := range map[string]struct{ path, src, want string }{
		"no writes":            {"hook.yaml", "executable: ./act\non: {stream: w}\n", "writes is required"},
		"batch for programs":   {"hook.yaml", "executable: ./act\nwrites: false\non: {stream: w}\nbatch: true\n", "batch is for a prompt"},
		"both triggers":        {"hook.yaml", "executable: ./act\nwrites: false\non: {stream: w}\nschedule: \"0 9 * * *\"\n", "not both"},
		"rate on a schedule":   {"hook.yaml", "executable: ./act\nwrites: false\nrate: 3\n", "rate is for a "},
		"staleness alone":      {"hook.yaml", "executable: ./act\nwrites: false\nstaleness: 1h\n", "staleness needs schedule"},
		"bad cron":             {"hook.yaml", "executable: ./act\nwrites: false\nschedule: every day\n", "cron"},
		"stop-grace":           {"hook.yaml", "executable: ./act\nwrites: false\nstop-grace: 11m\n", "stop-grace"},
		"prompt both":          {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.schedule: \"0 9 * * *\"\n---\nGo.", "not both"},
		"prompt batch":         {"x.prompt", "---\nautonomator.batch: true\n---\nGo.", "batch is for a "},
		"prompt parameters":    {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.parameters:\n  - {name: x, type: string}\n---\nGo.", "parameters"},
		"prompt effort":        {"x.prompt", "---\nautonomator.effort: extreme\n---\nGo.", "effort"},
		"expect on a schedule": {"hook.yaml", "executable: ./act\nwrites: false\nschedule: \"0 9 * * *\"\nexpect: {schedule: \"0 9 * * *\", grace: 1h}\n", "expect is for a "},
		"expect without grace": {"hook.yaml", "executable: ./act\nwrites: false\non: {stream: w}\nexpect: {schedule: \"0 9 * * *\"}\n", "expect needs schedule"},
		"expect bad cron":      {"hook.yaml", "executable: ./act\nwrites: false\non: {stream: w}\nexpect: {schedule: daily, grace: 1h}\n", "expect.schedule"},
		"prompt expect grace":  {"x.prompt", "---\nautonomator.on: {stream: w}\nautonomator.expect: {schedule: \"0 9 * * *\", grace: soon}\n---\nGo.", "expect.grace"},
	} {
		if _, err := Parse("r", c.path, c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (want %q)", name, err, c.want)
		}
	}
}
