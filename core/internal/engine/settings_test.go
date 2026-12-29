//go:build unix

package engine

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
)

func TestAnAutomationKeepsWhatsItsOwnWhenItsTriggerChanges(t *testing.T) {
	a := testApp(t)
	x := trustedProgram(t, a, "backup", "schedule: \"0 2 * * *\"\nsecrets: [{name: token}]\n", "true\n")
	set := ok(asked(a).SetSetting("routines.backup.timeout", "7m"))(t)
	if set.Key != "automations.backup.timeout" || set.Value != "7m" {
		t.Fatalf("by its former key: %+v", set)
	}
	if err := a.Plugins.Secrets.Set("program/backup/token", "t1"); err != nil {
		t.Fatal(err)
	}
	work := ok(a.RunConfig(x))(t).WorkFolder
	path := automations.Path(a.Layout.Automations(), "backup")
	src := string(ok(os.ReadFile(path))(t))
	onDisk := filepath.Join(filepath.Dir(path), "next.yaml")
	writeFile(t, onDisk, strings.Replace(src, "schedule: \"0 2 * * *\"", "on: {stream: cal}", 1))
	if _, err := a.define(t.Context(), defineAct{Store: Hooks.Name(), Name: "backup", From: onDisk, howDefined: howDefined{Replace: true}}, io.Discard); err != nil {
		t.Fatal(err)
	}
	a = a.reloaded(t)
	signInsRead(a)
	now := ok(a.InstalledAutomation("backup"))(t)
	c := ok(a.RunConfig(now))(t)
	if now.On == nil || c.Timeout.String() != "7m0s" || c.WorkFolder != work || !a.graph.automation("backup").enabled() {
		t.Errorf("on %v, timeout %s, works in %s, on: %v", now.On, c.Timeout, c.WorkFolder, a.graph.automation("backup").enabled())
	}
	if v := viewOf(t, a, now); !v.Program.Secrets[0].Stored {
		t.Error("its secret needs storing again")
	}
	if cfg, _ := os.ReadFile(a.Layout.Config()); strings.Contains(string(cfg), "backup") {
		t.Errorf("the config file has what's the automation's:\n%s", cfg)
	}

	if _, err := asked(a).Delete(Hooks, "backup"); err != nil {
		t.Fatal(err)
	}
	trustedProgram(t, a, "backup", "", "true\n")
	if s := ok(asked(a).GetSetting("automations.backup.timeout"))(t); !s.IsDefault {
		t.Errorf("a new one of that name has the deleted one's: %+v", s)
	}
}

func TestWhatsAnAutomationsOwnWaitsForItsFileToComeBack(t *testing.T) {
	a := testApp(t)
	path := writePrompt(t, a, "brief", "").Path()
	changeSetting(t, a, "automations.brief.timeout", "7m")
	ok(asked(a).AddMemory("brief", "Be brief"))(t)
	aside := filepath.Join(t.TempDir(), "brief.prompt")
	for _, move := range [][2]string{{path, aside}, {aside, path}} {
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
		told(t, a)
		a.graph.savedAtStop()
		a = a.reloaded(t)
	}
	def := ok(a.readAutomation("brief"))(t)
	if def.Config.Timeout.String() != "7m0s" || !slices.Equal(def.Memories, []string{"Be brief"}) {
		t.Fatalf("timeout %s, memories %q", def.Config.Timeout, def.Memories)
	}
}

func TestWhatTheFileNoLongerDeclaresCanBeReset(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "brief", "")
	saveAlso(t, a, "brief", "settings", `{"rate": "3", "params.old": "x", "timeout": "7m"}`)
	a = a.reloaded(t)
	n := a.graph.automation("brief")
	if _, err := asked(a).SetSetting("automations.brief.rate", "4"); err == nil {
		t.Error("set, though its file has no such setting")
	}
	writeFile(t, automations.Path(a.Layout.Automations(), "torn"), "---\nautonomator.schedule: [\n---\n")
	told(t, a)
	if _, err := asked(a).GetSetting("automations.torn.timeout"); err == nil || !strings.Contains(err.Error(), "torn") {
		t.Errorf("asked of one that doesn't load: %v", err)
	}
	for _, field := range []string{"rate", "params.old"} {
		if s := ok(asked(a).ChangeSetting("hooks.brief."+field, "", true))(t); s.Key != "automations.brief."+field || !s.IsDefault {
			t.Errorf("%+v", s)
		}
		if _, err := asked(a).ChangeSetting("automations.brief."+field, "", true); err == nil {
			t.Errorf("%s reset twice", field)
		}
	}
	if got := n.chosen(); !maps.Equal(got, map[string]string{"timeout": "7m"}) {
		t.Errorf("%v", got)
	}
}

func TestAnAutomationsSettingInTheConfigFileIsAnErrorSayingHowToSetIt(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "", "true\n")
	writeFile(t, a.Layout.Config(), "settings:\n  hooks.backup.timeout: 7m\n")
	told(t, a)
	p := verdictNow(a.graph.config()).Problems
	if len(p) != 1 || !strings.Contains(p[0].Fix.String(), "settings set automations.backup.timeout") {
		t.Fatalf("%+v", p)
	}
	if n := a.graph.automation("backup"); n.wrongIn(n.runnable()) != nil || len(n.chosen()) != 0 {
		t.Fatalf("it reached the automation: %v %+v", n.chosen(), n.wrongIn(n.runnable()))
	}
}
