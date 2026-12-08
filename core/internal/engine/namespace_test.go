package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

// Routine and hook files keyed automator.* are rewritten to autonomator.*,
// their bodies kept, and an install unedited before stays unedited.
func TestMigrateNamespace(t *testing.T) {
	a := testApp(t)
	old := "---\nautomator.schedule: \"0 9 * * *\"\nautomator.outcome: {done: Done., nothingToDo: []}\n---\nautomator.servers is in the body.\n"
	want := "---\nautonomator.schedule: \"0 9 * * *\"\nautonomator.outcome: {done: Done., nothingToDo: []}\n---\nautomator.servers is in the body.\n"
	routine := filepath.Join(a.Layout.Routines(), "standup"+routines.Ext)
	hook := filepath.Join(a.Layout.Hooks(), "triage", "hook.prompt")
	for _, p := range []string{routine, hook} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h, err := a.installedHash(templates.KindRoutine, "standup")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.installStore().Set("standup", installs.Record{Template: "t", Kind: templates.KindRoutine, Installed: h}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.migrateNamespace(); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{routine, hook} {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s:\n%s", p, got)
		}
	}
	f, _ := a.installStore().Load()
	if h, _ := a.installedHash(templates.KindRoutine, "standup"); f.Installs["standup"].Installed != h {
		t.Error("the migrated install counts as edited")
	}
}
