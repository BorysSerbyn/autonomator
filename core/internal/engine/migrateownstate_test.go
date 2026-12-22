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
  hooks.looping.rate: 3
  # mine
  llm.usage-limit: 40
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
	if want := "# mine\nllm.usage-limit: 40\nroutines.brief.params.notes: null"; !strings.HasSuffix(strings.ReplaceAll(strings.TrimSpace(cfg), "    ", ""), want) || strings.Contains(cfg, "backup") {
		t.Errorf("the config file:\n%s", cfg)
	}
	if p := a.graph.config().Verdict().Problems; len(p) != 1 || !strings.Contains(p[0].Fix.String(), "settings set automations.brief.params.notes") {
		t.Errorf("what couldn't be moved: %+v", p)
	}
}

func TestSettingsLeftInAConfigFileThatDoesntParseMoveOnceItsMended(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	writeFile(t, a.Layout.Config(), "settings:\n  routines.backup.timeout: 7m\n  llm.backend: [\n")
	a = asIfBefore(t, a, automationsOwnState)
	if left, _ := os.ReadFile(a.Layout.MigrationLeft()); !strings.Contains(string(left), "config.yaml") {
		t.Fatalf("what's left: %s", left)
	}
	writeFile(t, a.Layout.Config(), "settings:\n  routines.backup.timeout: 7m\n")
	a = a.reloaded(t)
	if got := a.graph.automation("backup").chosen()["timeout"]; got != "7m" || exists(a.Layout.MigrationLeft()) {
		t.Fatalf("timeout %q", got)
	}
}

func TestAProgramsDataIsFoundByItsNameAfterwards(t *testing.T) {
	const scheduled = "schedule: \"0 2 * * *\"\n"
	for _, c := range []struct {
		trigger      string
		had          []string
		used, beside string
	}{
		{onTicks, []string{"hook-data"}, "hook-data", ""},
		{scheduled, []string{"hook-data"}, "hook-data", ""},
		{onTicks, []string{"hook-data", "program-data"}, "hook-data", "program-data"},
		{scheduled, []string{"hook-data", "program-data"}, "program-data", "hook-data"},
	} {
		a := testApp(t)
		trustedProgram(t, a, "backup", c.trigger, "true\n")
		for _, dir := range c.had {
			writeFile(t, a.Layout.in(dir, "backup", "from"), dir)
		}
		a = asIfBefore(t, a, programDataByName)
		from := func(path string) string {
			b, _ := os.ReadFile(filepath.Join(path, "from"))
			return string(b)
		}
		if got := from(a.Layout.ProgramData("backup")); got != c.used {
			t.Errorf("%+v: its data is %q", c, got)
		}
		if got := from(a.Layout.ProgramData("backup.former")); got != c.beside {
			t.Errorf("%+v: kept beside it: %q", c, got)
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

func TestAHooksSecretsAreFoundByItsNameAfterwards(t *testing.T) {
	a := testApp(t)
	secret := "secrets: [{name: token}]\n"
	trustedProgram(t, a, "looping", onTicks+secret, "true\n")
	trustedProgram(t, a, "backup", "schedule: \"0 2 * * *\"\n"+secret, "true\n")
	trustedProgram(t, a, "broken", onTicks+secret, "true\n")
	writeFile(t, automations.Path(a.Layout.Automations(), "broken"), "executable: [\n")
	store := &failingSecrets{Store: a.Plugins.Secrets, failing: true}
	for key, v := range map[string]string{"hook/looping/token": "used", "program/looping/token": "stale", "hook/backup/token": "stale", "program/backup/token": "used", "hook/broken/token": "used"} {
		if err := store.Set(key, v); err != nil {
			t.Fatal(err)
		}
	}
	own := &App{Layout: a.Layout}
	if err := programSecretsByName(own, store); !errors.As(err, new(leftItem)) || len(joined(err)) != 2 {
		t.Fatalf("a locked keychain: %v", err)
	}
	store.failing = false
	for range 2 {
		if err := programSecretsByName(own, store); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"looping", "backup", "broken"} {
			if v, err := store.Get("program/" + name + "/token"); v != "used" {
				t.Errorf("%s has %q: %v", name, v, err)
			}
		}
	}
	for _, name := range []string{"looping", "broken"} {
		if _, stored, _ := secrets.Lookup(store, "hook/"+name+"/token"); stored {
			t.Errorf("%s's secret is still where it was, too", name)
		}
	}
}

func TestOnlyTheStartMovesWhatIsAnAutomationsOwn(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	state := a.Layout.StateOf(Hooks.key("backup"))
	good := ok(os.ReadFile(state))(t)
	writeFile(t, a.Layout.Config(), "settings:\n  routines.backup.timeout: 7m\n")
	writeFile(t, state, "{")
	a = asIfBefore(t, a, automationsOwnState)
	left := ok(os.ReadFile(a.Layout.MigrationLeft()))(t)
	if !strings.Contains(string(left), "backup.json") {
		t.Fatalf("what's left doesn't say why: %s", left)
	}
	writeFile(t, state, string(good))
	if err := a.Layout.migrate(nil, a.graph); err != nil {
		t.Fatal(err)
	}
	if now := ok(os.ReadFile(state))(t); !slices.Equal(now, good) {
		t.Fatalf("written while the daemon has it: %s", now)
	}
	a = a.reloaded(t)
	if got := a.graph.automation("backup").chosen()["timeout"]; got != "7m" || exists(a.Layout.MigrationLeft()) {
		t.Fatalf("at the next start: %q", got)
	}
}
