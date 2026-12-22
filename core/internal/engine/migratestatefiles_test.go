//go:build unix

package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

func beforeStateFiles(t *testing.T, a *App) *App {
	t.Helper()
	return asIfBefore(t, a, stateFiles)
}

func asIfBefore(t *testing.T, a *App, first migration) *App {
	t.Helper()
	step := slices.IndexFunc(migrations, func(m migration) bool {
		return reflect.ValueOf(m).Pointer() == reflect.ValueOf(first).Pointer()
	})
	writeFile(t, a.Layout.Migrated(), strconv.Itoa(step))
	return a.reloaded(t)
}

func savedOf(t *testing.T, a *App, s Store, name string) atomicfile.States {
	t.Helper()
	return ok(atomicfile.ReadStates(a.Layout.StateOf(s.key(name))))(t)
}

func formerState(t *testing.T, a *App, config string, more map[string]string) {
	t.Helper()
	trusted := map[string]json.RawMessage{}
	for _, o := range allKept[UserDefined](a.graph) {
		if r := o.installed().trusted.Load(); r != nil {
			trusted[o.Key()] = must(json.Marshal(map[string]any{"trust": r}))
		}
	}
	for key, raw := range more {
		entry := map[string]json.RawMessage{}
		_ = json.Unmarshal(trusted[key], &entry)
		if json.Unmarshal([]byte(raw), &entry) != nil {
			trusted[key] = json.RawMessage(raw)
			continue
		}
		trusted[key] = must(json.Marshal(entry))
	}
	if err := os.RemoveAll(a.Layout.in("state")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, a.Layout.State(), string(must(json.Marshal(trusted))))
	writeFile(t, a.Layout.Config(), config)
}

func TestWhatWasKeptOfEachThingMovesToAFileOfItsOwn(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "schedule: \"0 2 * * *\"\n", "true\n")
	trustedProgram(t, a, "looping", "on: {stream: cal, type: tick}\n", "true\n")
	trustedProgram(t, a, "awake", "on: {stream: cal, type: tick}\n", "true\n")
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nevents: {tick: It ticks}\n", "true\n")
	prompt := writePrompt(t, a, "brief", "autonomator.schedule: \"0 9 * * *\"\n").Path()
	src := strings.Replace(string(ok(os.ReadFile(prompt))(t)), "---\n", "---\nautonomator.enabled: false\n", 1)
	writeFile(t, prompt, src)
	h, _ := templates.FileHash(prompt)
	if err := a.formerInstalls().Set("brief", installs.Record{Template: "daily/brief", Installed: h}); err != nil {
		t.Fatal(err)
	}
	formerState(t, a, "settings:\n  routines.backup.enabled: false\n  routines.backup.timeout: 7m\n  # mine\n  history.max-runs: 50\n  routines.awake.enabled: false\n  hooks.awake.enabled: true\n  streams.cal.enabled: false\n",
		map[string]string{
			"automation:backup":  `{"clock": {"heard": "2026-12-01T09:00:00Z"}}`,
			"automation:looping": `{"pausedPastRate": ` + string(must(json.Marshal(said.T("too many runs")))) + `}`,
			"automation:gone":    `{"clock": {}}`,
			"automation:broken":  `5`,
			"stream:the clock":   `{"ticked": "2026-12-01T09:00:00Z"}`,
		})
	a = beforeStateFiles(t, a)

	for name, paused := range map[string]bool{"backup": true, "looping": true, "awake": false, "brief": true} {
		if n := a.graph.automation(name); n.enabled() == paused || n.trusted.Load() == nil {
			t.Errorf("%s: enabled %v, trusted %v", name, n.enabled(), n.trusted.Load())
		}
	}
	if why := a.graph.automation("looping").pastRate(); why == nil || why.String() != "too many runs" {
		t.Errorf("why the app paused it: %v", why)
	}
	if s := ok(a.StreamView("cal"))(t); s.Enabled || !s.Trusted {
		t.Errorf("the stream: enabled %v, trusted %v", s.Enabled, s.Trusted)
	}
	if e := savedOf(t, a, Hooks, "backup"); !strings.Contains(string(e["heard"]), "2026-12-01") || e["clock"] != nil {
		t.Errorf("what the clock knew of it: %s", e)
	}
	if exists(a.Layout.StateOf("automation:gone")) {
		t.Error("an entry that says nothing got a file")
	}
	if kept, _ := filepath.Glob(a.Layout.in("state.unreadable-*.json")); len(kept) != 1 || folderProblem(t, a, "automation:broken") == nil {
		t.Errorf("the entry that couldn't be read: %v", kept)
	}
	states := ok(atomicfile.ReadStates(a.Layout.State()))(t)
	for key := range states {
		if key != "stream:the clock" && slices.ContainsFunc(stores, func(s Store) bool { return strings.HasPrefix(key, s.key("")) }) {
			t.Errorf("state.json still has %s", key)
		}
	}
	if states["stream:the clock"] == nil {
		t.Error("the clock's own entry left state.json")
	}
	if cfg := string(ok(os.ReadFile(a.Layout.Config()))(t)); strings.Contains(cfg, "enabled") || !strings.Contains(cfg, "# mine") || strings.Contains(cfg, "backup") {
		t.Errorf("the config file: %s", cfg)
	}
	if now := string(ok(os.ReadFile(prompt))(t)); now != strings.Replace(src, "autonomator.enabled: false\n", "", 1) {
		t.Errorf("the prompt: %s", now)
	}
	if rec := a.graph.automation("brief").template.Load(); rec == nil || rec.Installed != ok(a.installedHash("brief"))(t) || exists(a.formerInstalls().Path) {
		t.Errorf("its template's record counts it as edited: %+v", rec)
	}
}

func TestAMoveToStateFilesCutShortIsFinished(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"backup", "albums"} {
		trustedProgram(t, a, name, "schedule: \"0 2 * * *\"\n", "true\n")
	}
	formerState(t, a, "settings:\n  routines.backup.enabled: false\n  routines.albums.enabled: false\n", map[string]string{
		"automation:backup": `{"waiting": ["former"]}`,
	})
	writeFile(t, a.Layout.StateOf("automation:backup"), `{"waiting": ["moved"], "paused": {}}`)
	a = beforeStateFiles(t, a)
	if ids := a.graph.automation("backup").waiting.ids(); !slices.Equal(ids, []string{"moved"}) {
		t.Errorf("a file already there was written over: %v", ids)
	}
	if n := a.graph.automation("albums"); n.enabled() || n.trusted.Load() == nil {
		t.Errorf("what wasn't moved yet: enabled %v, trusted %v", n.enabled(), n.trusted.Load())
	}
	if _, err := a.SetEnabled(Hooks, "albums", true); err != nil {
		t.Fatal(err)
	}
	if a = beforeStateFiles(t, a); !a.graph.automation("albums").enabled() || a.graph.automation("backup").enabled() {
		t.Error("moving again changed what's paused")
	}
}

func TestAPauseInAConfigFileThatDoesntParseIsKept(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "schedule: \"0 2 * * *\"\n", "true\n")
	formerState(t, a, "settings:\n  routines.backup.enabled: false # for now\n  llm.backend: [\n", nil)
	a = beforeStateFiles(t, a)
	writeFile(t, a.Layout.Config(), strings.Replace(string(ok(os.ReadFile(a.Layout.Config()))(t)), "[", "api", 1))
	told(t, a)
	if n := a.graph.automation("backup"); n.enabled() || n.wrongIn(n.runnable()) != nil {
		t.Fatalf("once the config file is put right: enabled %v, %+v", n.enabled(), n.wrongIn(n.runnable()))
	}
}

func TestWhatHappensWhileAMigrationCantFinishIsKeptAndSoIsWhatItWouldHaveMoved(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"backup", "albums"} {
		trustedProgram(t, a, name, "schedule: \"0 2 * * *\"\n", "true\n")
	}
	formerState(t, a, "settings:\n  routines.backup.enabled: false\n", nil)
	if err := os.RemoveAll(a.Layout.Locks()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, a.Layout.Locks(), "in the way")
	a = beforeStateFiles(t, a)
	if a.MigrationProblem() == nil || a.graph.automation("albums").trusted.Load() != nil {
		t.Fatal("it migrated")
	}
	if _, err := a.SetEnabled(Hooks, "albums", false); err != nil {
		t.Fatal(err)
	}
	a.graph.savedAtStop()

	if err := os.Remove(a.Layout.Locks()); err != nil {
		t.Fatal(err)
	}
	attempted.Delete(a.Layout.Data())
	a = a.reloaded(t)
	for _, name := range []string{"backup", "albums"} {
		if n := a.graph.automation(name); n.enabled() || n.trusted.Load() == nil {
			t.Errorf("%s: enabled %v, trusted %v", name, n.enabled(), n.trusted.Load())
		}
	}
}

func TestSettingsThatDisagreeOnWhetherItsPausedLeaveItPaused(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	writeFile(t, automations.Path(a.Layout.Automations(), "backup"), "executable: [\n")
	formerState(t, a, "settings:\n  hooks.backup.enabled: true\n  routines.backup.enabled: false\n", nil)
	a = beforeStateFiles(t, a)
	if a.graph.automation("backup").enabled() {
		t.Fatal("resumed")
	}
}

func TestWhatAnEarlierVersionReadAsOnIsOn(t *testing.T) {
	for value, on := range map[string]bool{"true": true, "True": true, `"true"`: true, "yes": true, "false": false, "no": false, `'False'`: false} {
		if _, got := withoutEnabled("---\nautonomator.enabled: " + value + "\n---\nGo.\n"); got != on {
			t.Errorf("%s: on %v", value, got)
		}
	}
}

func saveAlso(t *testing.T, a *App, name, field, value string) {
	t.Helper()
	entry := savedOf(t, a, Hooks, name)
	entry[field] = json.RawMessage(value)
	if err := atomicfile.WriteJSON(a.Layout.StateOf(Hooks.key(name)), entry); err != nil {
		t.Fatal(err)
	}
}
