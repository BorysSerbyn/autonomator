package prompts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func TestLoadFixtureFolder(t *testing.T) {
	if set, err := Load(filepath.Join(t.TempDir(), "nope")); err != nil || len(set.Prompts) != 0 || len(set.Broken) != 0 {
		t.Fatalf("a missing folder: %+v, %v", set, err)
	}
	set, err := Load("testdata/routines")
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, r := range set.Prompts {
		names = append(names, r.Name())
	}
	if got := strings.Join(names, ","); got != "bad-cron,no-schedule,standup" {
		t.Fatalf("routines = %s", got)
	}
	s, _ := find(set, "standup")
	if s.Values["schedule"] != "15 9 * * 1-5" || s.Values["staleness"] != "15m" || len(s.Servers) != 3 || len(s.Tools) != 2 {
		t.Fatalf("standup parsed wrong: %+v", s)
	}
	if n, _ := find(set, "no-schedule"); n.Values["schedule"] != nil {
		t.Fatal("no-schedule should be manual-only")
	}

	if set.Partials["about-me"] != "I am a test user." || len(set.Partials) != 1 {
		t.Fatalf("partials = %v", set.Partials)
	}

	var broken []string
	for _, e := range set.Broken {
		broken = append(broken, filepath.Base(e.Path))
	}
	sort.Strings(broken)
	want := "_memories.prompt,standup.v2.prompt,typo.prompt"
	if got := strings.Join(broken, ","); got != want {
		t.Fatalf("errors = %s, want %s", got, want)
	}
	if _, err := find(set, "typo"); err == nil || !strings.Contains(err.Error(), "schedul") {
		t.Fatalf("a broken prompt should say why, got %v", err)
	}
}

func TestCRLFAndToolsWithoutServers(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "win.prompt"), []byte("---\r\nautonomator.servers: [notes]\r\ntools: [list_notes]\r\n---\r\nHi\r\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "noservers.prompt"), []byte("---\ntools: [a]\n---\nhi"), 0o600)
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Prompts) != 2 || len(set.Broken) != 0 {
		t.Fatalf("a CRLF prompt, and one listing a tool with no servers: %+v %v", set.Prompts, set.Broken)
	}
}

func TestRoutineFields(t *testing.T) {
	dir := t.TempDir()
	write := func(name, front string) {
		_ = os.WriteFile(filepath.Join(dir, name+".prompt"), []byte("---\nmodel: anthropic/claude-haiku-5-5\n"+front+"---\nhi"), 0o600)
	}
	write("full", "autonomator.schedule: \"20 9 * * 1-5\"\nautonomator.timeout: 90m\n")
	write("permissions", "autonomator.permissions: [notifications]\n")
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := find(set, "full")
	if err != nil {
		t.Fatal(err)
	}
	if r.Values["timeout"] != "90m" {
		t.Fatalf("parsed: %+v", r)
	}
	for _, bad := range []string{"permissions"} {
		if _, err := find(set, bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestParameters(t *testing.T) {
	dir := t.TempDir()
	write := func(name, front string) {
		_ = os.WriteFile(filepath.Join(dir, name+".prompt"), []byte("---\n"+front+"---\nhi"), 0o600)
	}
	write("ok", "autonomator.parameters:\n  - {name: lookback, type: duration, default: 72h}\n  - {name: tone, type: enum, enum: [brief, full]}\n")
	write("badtype", "autonomator.parameters:\n  - {name: x, type: color}\n")
	write("reserved", "autonomator.parameters:\n  - {name: today, type: string}\n")
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := find(set, "ok")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Params) != 2 || r.Params[0].Setting("routines.ok.").Default != "72h" {
		t.Fatalf("parameters: %+v", r.Params)
	}
	for _, bad := range []string{"badtype", "reserved"} {
		if _, err := find(set, bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestAPromptListsTheProvidersItCanRunOn(t *testing.T) {
	for front, want := range map[string]string{
		"": "",
		"autonomator.llmProviders: [codex, desk]": "codex, desk",
		"autonomator.llmProviders:\n  - claude-code: {model: opus, effort: high}\n  - codex: {effort: low}\n  - desk": "claude-code model=opus effort=high, codex effort=low, desk",
		"autonomator.backends: [claude-code, api]":                                                          "claude-code, anthropic, apple, ollama",
		"autonomator.backends: [claude-code]\nmodel: anthropic/claude-sonnet-5-5\nautonomator.effort: high": "claude-code model=claude-sonnet-5-5 effort=high",
		"model: anthropic/claude-sonnet-5-5\nautonomator.effort: high":                                      "",
	} {
		p, err := Parse("", "p", "---\n"+front+"\n---\nGo.\n")
		if err != nil {
			t.Errorf("%s: %v", front, err)
			continue
		}
		if list, _ := p.Values[settings.LLMProvidersField].(settings.LLMProviders); list.String() != want {
			t.Errorf("%s: lists %q", front, list)
		}
	}
	for front, why := range map[string]string{
		"autonomator.llmProviders: []":                                           "at least one",
		"autonomator.llmProviders: codex":                                        "a list",
		"autonomator.llmProviders: [codex, codex]":                               "listed twice",
		"autonomator.llmProviders: [{codex: {speed: high}}]":                     "speed",
		"autonomator.llmProviders: [codex]\nmodel: opus":                         "its own model and effort",
		"autonomator.llmProviders: [codex]\nautonomator.effort: high":            "its own model and effort",
		"autonomator.llmProviders: [codex]\nautonomator.backends: [claude-code]": "backends",
	} {
		if _, err := Parse("", "p", "---\n"+front+"\n---\nGo.\n"); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", front, err)
		}
	}
}

func TestParamsComputedFields(t *testing.T) {
	src := "---\nautonomator.parameters:\n  - name: channel\n    type: string\n  - name: title\n    type: string\n    default: Daily\n---\nHi.\n"
	r, err := Parse("p.prompt", "p", src)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Params[0].Required || r.Params[1].Required || r.Params[1].DefaultText != "Daily" {
		t.Errorf("params: %+v", r.Params)
	}
	if _, err := Parse("p.prompt", "p", strings.Replace(src, "type: string\n  - name: title", "type: string\n    required: false\n  - name: title", 1)); err == nil {
		t.Error("a routine file set required")
	}
}

func TestToolsNamedWithTheirServer(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "both.prompt"), []byte("---\nautonomator.servers: [chat, chat-work]\ntools: [chat/search, chat-work/search, react]\n---\nhi"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "other.prompt"), []byte("---\nautonomator.servers: [chat]\ntools: [chat-work/search]\n---\nhi"), 0o600)
	set, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Prompts) != 1 || len(set.Prompts[0].Tools) != 3 {
		t.Fatalf("routines: %+v", set.Prompts)
	}
	if len(set.Broken) != 1 || !strings.Contains(set.Broken[0].Error(), "chat-work isn't one of its servers") {
		t.Fatalf("errors: %v", set.Broken)
	}
}

func TestFixedValuesAreWrittenOutForItsOwnPlugins(t *testing.T) {
	parse := func(fixed string) (Definition, error) {
		return Parse("x.prompt", "x", "---\nautonomator.servers: [cogsworth]\ntools: [plan]\nautonomator.fixed"+fixed+"\n---\nhi")
	}
	for _, same := range []string{": {cogsworth: {project: acme}}", ".cogsworth: {project: acme}"} {
		if d, err := parse(same); err != nil || d.Fixed["cogsworth"]["project"] != "acme" {
			t.Errorf("%s: %+v, %v", same, d, err)
		}
	}
	for bad, want := range map[string]string{
		": {elsewhere: {project: acme}}":            "elsewhere isn't one of its servers",
		": {cogsworth: {project: '{{project}}'}}":   "without trusting it again",
		": {cogsworth: {project: }}":                "has no value",
		": {cogsworth: {id: 12345678901234567890}}": "quote it",
		":": "want each plugin's arguments",
	} {
		if _, err := parse(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want it refused with %q, got %v", bad, want, err)
		}
	}
}

func TestOutcomeContract(t *testing.T) {
	const head = "---\nautonomator.servers: [slack]\ntools: [slack_read_channel, slack_send_message]\n"
	r, err := Parse("scrum.prompt", "scrum", head+`autonomator.outcome:
  done: A reply is posted in today's Polly "Daily Stand-Up" thread.
  nothingToDo: ["I already replied in today's thread", "No stand-up today (a holiday)"]
  writes: [slack_send_message]
---
Go.`)
	if err != nil {
		t.Fatal(err)
	}
	c := r.Outcome
	if !c.Declared() || len(c.NothingToDo) != 2 || len(c.Writes) != 1 || c.Writes[0] != "slack_send_message" {
		t.Fatalf("contract: %+v", c)
	}
	dotted, err := Parse("d.prompt", "d", head+"autonomator.outcome.done: Posted.\nautonomator.outcome.nothingToDo: []\n---\nGo.")
	if err != nil || dotted.Outcome.Done != "Posted." || len(dotted.Outcome.NothingToDo) != 0 {
		t.Fatalf("dotted: %+v, %v", dotted.Outcome, err)
	}
	none, err := Parse("n.prompt", "n", head+"---\nGo.")
	if err != nil || none.Outcome.Declared() || !errors.Is(RequireOutcome(none.Prompt), ErrNoOutcome) {
		t.Fatalf("no contract: %+v, %v", none.Outcome, err)
	}
	for bad, want := range map[string]string{
		"autonomator.outcome:\n  nothingToDo: [x]\n":                                                          "outcome.done",
		"autonomator.outcome:\n  done: d\n  nothingToDo: []\n  writes: [slack_react]\n":                       `"slack_react" isn't one of its tools`,
		"autonomator.outcome:\n  done: d\n  nothingToDo: [a, a]\n":                                            "listed twice",
		"autonomator.outcome.done: d\nautonomator.outcome.nothingToDo: []\nautonomator.outcome:\n  done: e\n": "written twice",
	} {
		if _, err := Parse("b.prompt", "b", head+bad+"---\nGo."); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err %v, want %q", bad, err, want)
		}
	}
}

func find(s *Set, name string) (Definition, error) {
	for _, b := range s.Broken {
		if b.Name == name {
			return Definition{}, b
		}
	}
	i := slices.IndexFunc(s.Prompts, func(r Definition) bool { return r.Name() == name })
	if i < 0 {
		return Definition{}, fmt.Errorf("no prompt %q", name)
	}
	return s.Prompts[i], nil
}
