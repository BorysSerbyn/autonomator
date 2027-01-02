//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

func TestAnAutomationIsForgottenTheSameWayHoweverItGoes(t *testing.T) {
	for how, goes := range map[string]func(t *testing.T, a *App, store *lockedSecrets){
		"deleted": func(t *testing.T, a *App, store *lockedSecrets) {
			store.locked = false
			ok(asked(a).Delete(Hooks, "backup"))(t)
		},
		"its file taken away long ago": func(t *testing.T, a *App, store *lockedSecrets) {
			if err := os.RemoveAll(filepath.Dir(automations.Path(a.Layout.Automations(), "backup"))); err != nil {
				t.Fatal(err)
			}
			told(t, a)
			restarted(a)
			tried := func() error {
				err := ranNamed(a, "delete the secrets of automation backup once it's long gone")
				if err := ranNamed(a, "forget automation backup once it's long gone"); err != nil {
					t.Fatal(err)
				}
				if err := a.graph.settle(t.Context()); err != nil {
					t.Fatal(err)
				}
				a.graph.savedAtStop()
				return err
			}
			if err := tried(); err != nil || !exists(a.Layout.StateOf("automation:backup")) {
				t.Fatalf("what's its own went with its file, which may come back: %v", err)
			}
			longAgo := time.Now().AddDate(-1, 0, 0)
			sets(a.graph, func(w state.Write) { a.graph.automation("backup").fileGone.Store(w, &longAgo) })
			if err := tried(); err == nil || !exists(a.Layout.StateOf("automation:backup")) {
				t.Fatalf("with the keychain locked, what names its secrets went: %v", err)
			}
			store.locked = false
			if err := tried(); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			trustedProgram(t, a, "backup", "secrets: [{name: token}]\non: {stream: pings}\n", "true\n")
			changeSetting(t, a, "automations.backup.timeout", "7m")
			keys := []string{"program/backup/token", pingKey("backup")}
			store := keepingSecrets(t, a, keys...)
			a.graph.savedAtStop()

			goes(t, a, store)
			a.graph.savedAtStop()
			if left := stillStored(t, a, keys...); len(left) != 0 {
				t.Errorf("still in the keychain: %q", left)
			}
			if exists(a.Layout.StateOf("automation:backup")) || a.graph.keptIn(Hooks, "backup") != nil {
				t.Error("its state is kept")
			}
		})
	}
}
