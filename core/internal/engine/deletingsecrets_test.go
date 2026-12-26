//go:build unix

package engine

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type lockedSecrets struct {
	secrets.Store
	locked bool
}

func (s *lockedSecrets) Delete(key string) error {
	if _, stored, _ := secrets.Lookup(s.Store, key); stored && s.locked {
		return errors.New("the keychain is locked")
	}
	return s.Store.Delete(key)
}

func keepingSecrets(t *testing.T, a *App, keys ...string) *lockedSecrets {
	t.Helper()
	store := &lockedSecrets{Store: a.Plugins.Secrets, locked: true}
	a.Plugins.Secrets = store
	for _, key := range keys {
		if err := store.Set(key, "x"); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func stillStored(t *testing.T, a *App, keys ...string) (stored []string) {
	t.Helper()
	for _, key := range keys {
		if _, is, err := secrets.Lookup(a.Plugins.Secrets, key); err != nil {
			t.Fatal(err)
		} else if is {
			stored = append(stored, key)
		}
	}
	return stored
}

func TestAThingIsntDeletedWhileTheKeychainKeepsItsSecrets(t *testing.T) {
	a := testApp(t)
	x := trustedProgram(t, a, "backup", "secrets: [{name: token}]\n", "true\n")
	writePrompt(t, a, "standup", "schedule: \"0 9 * * *\"\n")
	store := keepingSecrets(t, a, "program/backup/token")
	if _, err := asked(a).Delete(Hooks, "backup"); err == nil || !strings.Contains(err.Error(), "the keychain is locked") {
		t.Fatalf("deleted while the keychain is locked: %v", err)
	}
	a = a.reloaded(t)
	if why, err := asked(a).Untrusted(Hooks, "backup"); err != nil || !why.IsZero() || !exists(x.Path()) {
		t.Fatalf("it isn't as it was: %v %v", why, err)
	}
	if _, err := asked(a).Delete(Hooks, "standup"); err != nil {
		t.Fatalf("one with no secrets: %v", err)
	}
	store.locked = false
	if _, err := asked(a).Delete(Hooks, "backup"); err != nil {
		t.Fatal(err)
	}
	if left := stillStored(t, a, "program/backup/token"); len(left) != 0 || exists(x.Path()) {
		t.Fatalf("left behind: %q", left)
	}
}

type secretsWatched struct {
	secrets.Store
	deleting func(key string) error
}

func (s *secretsWatched) Delete(key string) error {
	if err := s.deleting(key); err != nil {
		return err
	}
	return s.Store.Delete(key)
}

func TestARefusedDeleteLeavesEverySecret(t *testing.T) {
	for how, refusing := range map[string]func(a *App, key string) error{
		"the keychain keeps the second": func(_ *App, key string) error {
			if key == "program/backup/b" {
				return errors.New("denied")
			}
			return nil
		},
		"it starts running meanwhile": func(a *App, _ string) error {
			_, err := a.graph.automation("backup").automator.file(history.Entry{Run: runstatus.Run{Origin: occurrence.Manual, StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning}})
			return err
		},
	} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			trustedProgram(t, a, "backup", "secrets: [{name: a}, {name: b}]\non: {stream: pings}\n", "true\n")
			keys := []string{"program/backup/a", "program/backup/b", pingKey("backup")}
			keepingSecrets(t, a, keys...).locked = false
			a.Plugins.Secrets = &secretsWatched{a.Plugins.Secrets, func(key string) error { return refusing(a, key) }}
			if _, err := asked(a).Delete(Hooks, "backup"); err == nil {
				t.Fatal("deleted")
			}
			if left := stillStored(t, a, keys...); len(left) != len(keys) || a.graph.at(Hooks, "backup") == nil {
				t.Fatalf("still stored: %q", left)
			}
		})
	}
}

func TestAPingAddressGoesWithItsAutomationThoughItLeftPings(t *testing.T) {
	leaves := func(t *testing.T, a *App) *App {
		x := ok(a.InstalledAutomation("backup"))(t)
		raw := string(ok(os.ReadFile(x.Path()))(t))
		writeFile(t, x.Path(), strings.Replace(raw, "on: {stream: pings}", `schedule: "0 9 * * *"`, 1))
		told(t, a)
		if a.graph.automation("backup").onPings() {
			t.Fatal("it's still on pings")
		}
		a.graph.savedAtStop()
		return a.reloaded(t)
	}
	for how, goes := range map[string]func(t *testing.T, a *App) *App{
		"left before a restart": leaves,
		"left before the upgrade": func(t *testing.T, a *App) *App {
			a = leaves(t, a)
			writeFile(t, a.Layout.StateOf(Hooks.key("backup")), "{}")
			return asIfBefore(t, a, whichHeardPings)
		},
	} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addPinged(t, a, "backup", trustedProgram(t, testApp(t), "backup", "on: {stream: pings}\n", "true\n").Path(), false)
			if left := stillStored(t, a, pingKey("backup")); len(left) != 1 {
				t.Fatal("it has no address")
			}
			a = goes(t, a)
			ok(asked(a).Delete(Hooks, "backup"))(t)
			if left := stillStored(t, a, pingKey("backup")); len(left) != 0 {
				t.Fatal("its address outlives it")
			}
		})
	}
}
