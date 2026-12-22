//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestAnAutomationIsForgottenTheSameWayHoweverItGoes(t *testing.T) {
	for how, goes := range map[string]func(t *testing.T, a *App){
		"deleted": func(t *testing.T, a *App) { ok(a.Delete(Hooks, "backup"))(t) },
		"its file taken away long ago": func(t *testing.T, a *App) {
			if err := os.RemoveAll(filepath.Dir(automations.Path(a.Layout.Automations(), "backup"))); err != nil {
				t.Fatal(err)
			}
			told(t, a)
			if !exists(a.Layout.StateOf("automation:backup")) {
				t.Fatal("what's its own went with its file, which may come back")
			}
			if err := a.change(&goneForgotten{a.graph.goneSince(time.Now().Add(time.Hour))}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			trustedProgram(t, a, "backup", "secrets: [{name: token}]\n", "true\n")
			changeSetting(t, a, "automations.backup.timeout", "7m")
			keys := []string{"program/backup/token", pingKey("backup")}
			for _, key := range keys {
				if err := a.Plugins.Secrets.Set(key, "x"); err != nil {
					t.Fatal(err)
				}
			}
			a.graph.savedAtStop()

			goes(t, a)
			a.graph.savedAtStop()
			if err := a.graph.keychain().keepInLine(a.graph); err != nil {
				t.Fatal(err)
			}
			for _, key := range keys {
				if _, stored, _ := secrets.Lookup(a.Plugins.Secrets, key); stored {
					t.Errorf("%s is still in the keychain", key)
				}
			}
			if exists(a.Layout.StateOf("automation:backup")) || a.graph.keptIn(Hooks, "backup") != nil {
				t.Error("its state is kept")
			}
		})
	}
}
