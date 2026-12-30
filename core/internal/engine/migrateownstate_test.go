//go:build unix

package engine

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const onTicks = "on: {stream: cal, type: tick}\n"

func TestWhatTheConfigFileSetForAnAutomationMovesToItsStateFile(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "schedule: \"0 2 * * *\"\n", "true\n")
	trustedProgram(t, a, "looping", onTicks, "true\n")
	writePrompt(t, a, "brief", "")
	changeSetting(t, a, "automations.backup.staleness", "3h")
	writeFile(t, a.Layout.Config(), `settings:
  # how long I give it
  routines.backup.timeout: 7m
  routines.backup.staleness: 1h
  hooks.backup.timeout: 9m
  hooks.backup.staleness: 1h
  hooks.looping.rate: 3
  # mine
  history.retention-days: 40
  routines.brief.builtinTools: [Read, Bash]
  hooks.gone.timeout: 5m
  routines.brief.params.notes: null
`)
	a = asIfBefore(t, a, automationsOwnState)

	for name, want := range map[string]map[string]string{
		"backup":  {"timeout": "7m", "staleness": "3h"},
		"looping": {"rate": "3"},
		"brief":   {"builtinTools": "Read,Bash"},
	} {
		n := a.graph.automation(name)
		if got := n.chosen(); !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
		if name != "brief" && n.trusted.Load() == nil {
			t.Errorf("%s isn't trusted any more", name)
		}
	}
	if e := savedOf(t, a, Hooks, "gone"); !strings.Contains(string(e["settings"]), "5m") {
		t.Errorf("what was set for one whose file is gone: %s", e)
	}
	cfg := string(ok(os.ReadFile(a.Layout.Config()))(t))
	if want := "settings:\n# mine\nhistory.retention-days: 40\nroutines.brief.params.notes: null"; strings.ReplaceAll(strings.TrimSpace(cfg), "    ", "") != want {
		t.Errorf("the config file:\n%s", cfg)
	}
	if p := verdictNow(a.graph.config()).Problems; len(p) != 1 || !strings.Contains(p[0].Fix.String(), "settings set automations.brief.params.notes") {
		t.Errorf("what couldn't be moved: %+v", p)
	}
}

func TestSettingsInAConfigFileThatDoesntParseMoveAtTheStartOnceItsMended(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	state := a.Layout.StateOf(Hooks.key("backup"))
	was := ok(os.ReadFile(state))(t)
	writeFile(t, a.Layout.Config(), "settings:\n  routines.backup.timeout: 7m\n  llm.backend: [\n")
	a = asIfBefore(t, a, automationsOwnState)
	if left := a.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], "config.yaml") {
		t.Fatalf("what's left: %q", left)
	}
	writeFile(t, a.Layout.Config(), "settings:\n  routines.backup.timeout: 7m\n")
	if err := a.Layout.migrate(nil, a.graph); err != nil {
		t.Fatal(err)
	}
	if now := ok(os.ReadFile(state))(t); !slices.Equal(now, was) || len(a.Layout.leftUnconverted()) != 1 {
		t.Fatalf("written while the daemon has it: %s", now)
	}
	a = a.reloaded(t)
	if got := a.graph.automation("backup").chosen()["timeout"]; got != "7m" || exists(a.Layout.MigrationLeft()) {
		t.Fatalf("timeout %q", got)
	}
}

func TestAnUnreadableStateFileIsSetAsideForWhatMovesIn(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	writeFile(t, a.Layout.Config(), "settings:\n  routines.backup.timeout: 7m\n")
	writeFile(t, a.Layout.StateOf(Hooks.key("backup")), "{")
	a = asIfBefore(t, a, automationsOwnState)
	if got := a.graph.automation("backup").chosen()["timeout"]; got != "7m" || exists(a.Layout.MigrationLeft()) || len(a.Layout.setAsideKept()) != 1 {
		t.Fatalf("timeout %q, set aside: %q", got, a.Layout.setAsideKept())
	}
}

func TestAProgramsDataIsFoundByItsNameAfterwards(t *testing.T) {
	const scheduled = "schedule: \"0 2 * * *\"\n"
	for _, c := range []struct {
		trigger string
		had     []string
		empty   string
		used    string
	}{
		{onTicks, []string{"hook-data"}, "", "hook-data"},
		{scheduled, []string{"hook-data"}, "", "hook-data"},
		{onTicks, []string{"hook-data", "program-data"}, "", "hook-data"},
		{scheduled, []string{"hook-data", "program-data"}, "", "program-data"},
		{onTicks, []string{"program-data"}, "hook-data", "program-data"},
		{scheduled, []string{"hook-data"}, "program-data", "hook-data"},
		{onTicks, []string{"hook-data"}, "program-data", "hook-data"},
		{scheduled, []string{"program-data"}, "hook-data", "program-data"},
	} {
		a := testApp(t)
		trustedProgram(t, a, "backup", c.trigger, "true\n")
		for _, dir := range c.had {
			writeFile(t, a.Layout.in(dir, "backup", "from"), dir)
		}
		if c.empty != "" {
			if err := os.MkdirAll(a.Layout.in(c.empty, "backup"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		a = asIfBefore(t, a, programDataByName)
		from := func(path string) string {
			b, _ := os.ReadFile(filepath.Join(path, "from"))
			return string(b)
		}
		if got := from(a.Layout.ProgramData("backup")); got != c.used {
			t.Errorf("%+v: its data is %q", c, got)
		}
		if beside := glob(a.Layout.ProgramData(""), "*"); len(beside) != 1 || len(a.Layout.leftUnconverted()) != 0 {
			t.Errorf("%+v: what it no longer uses: %q, %q", c, beside, a.Layout.leftUnconverted())
		}
		link := a.Layout.in("hook-data", "backup")
		if c.trigger != onTicks {
			if exists(link) {
				t.Errorf("%+v: a link where it never looked", c)
			}
			continue
		}
		if got := from(link); got != c.used {
			t.Errorf("%+v: where its script may look: %q", c, got)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if asIfBefore(t, a, programDataByName); from(link) != c.used {
			t.Errorf("%+v: cut short before its link, it never gets one", c)
		}
	}
}

func TestDataIsntDeletedWhileNothingSaysWhichItsProgramUses(t *testing.T) {
	a := testApp(t)
	broken := automations.Path(a.Layout.Automations(), "broken")
	if err := os.MkdirAll(filepath.Dir(broken), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, broken, "executable: [\n")
	for _, name := range []string{"broken", "gone"} {
		for _, dir := range []string{"hook-data", "program-data"} {
			writeFile(t, a.Layout.in(dir, name, "from"), dir)
		}
	}
	a = asIfBefore(t, a, programDataByName)
	for _, name := range []string{"broken", "gone"} {
		if !exists(a.Layout.in("hook-data", name, "from")) || !exists(a.Layout.in("program-data", name, "from")) {
			t.Errorf("%s lost data", name)
		}
	}
	if left := a.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], "broken") {
		t.Errorf("%q", left)
	}
}

func TestAHooksSecretsAreFoundByItsNameAfterwards(t *testing.T) {
	a := testApp(t)
	secret := "secrets: [{name: token}]\n"
	trustedProgram(t, a, "looping", onTicks+secret, "true\n")
	trustedProgram(t, a, "backup", "schedule: \"0 2 * * *\"\n"+secret, "true\n")
	trustedProgram(t, a, "broken", onTicks+secret, "true\n")
	trustedProgram(t, a, "turned", "schedule: \"0 2 * * *\"\n"+secret, "true\n")
	writeFile(t, automations.Path(a.Layout.Automations(), "broken"), "executable: [\n")
	store := &failingSecrets{Store: a.Plugins.Secrets, failing: true}
	for key, v := range map[string]string{"hook/looping/token": "used", "program/looping/token": "stale", "hook/backup/token": "stale", "program/backup/token": "used", "hook/broken/token": "used", "hook/turned/token": "used"} {
		if err := store.Set(key, v); err != nil {
			t.Fatal(err)
		}
	}
	own := &App{Layout: a.Layout}
	if err := programSecretsByName(own, store); !errors.As(err, new(leftItem)) || len(joined(err)) != 4 {
		t.Fatalf("a locked keychain: %v", err)
	}
	store.failing = false
	for range 2 {
		if err := programSecretsByName(own, store); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"looping", "backup", "broken", "turned"} {
			if v, err := store.Get("program/" + name + "/token"); v != "used" {
				t.Errorf("%s has %q: %v", name, v, err)
			}
		}
	}
	for _, name := range []string{"looping", "backup", "broken", "turned"} {
		if _, stored, _ := secrets.Lookup(store, "hook/"+name+"/token"); stored {
			t.Errorf("%s's former secret is kept for good", name)
		}
	}
}
