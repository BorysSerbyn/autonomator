//go:build unix

package engine

import (
	"errors"
	"os"
	"strings"
	"testing"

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
	if _, err := a.Delete(Hooks, "backup"); err == nil || !strings.Contains(err.Error(), "the keychain is locked") {
		t.Fatalf("deleted while the keychain is locked: %v", err)
	}
	a = a.reloaded(t)
	if why, err := a.Untrusted(Hooks, "backup"); err != nil || !why.IsZero() || !exists(x.Path()) {
		t.Fatalf("it isn't as it was: %v %v", why, err)
	}
	if _, err := a.Delete(Hooks, "standup"); err != nil {
		t.Fatalf("one with no secrets: %v", err)
	}
	store.locked = false
	if _, err := a.Delete(Hooks, "backup"); err != nil {
		t.Fatal(err)
	}
	if left := stillStored(t, a, "program/backup/token"); len(left) != 0 || exists(x.Path()) {
		t.Fatalf("left behind: %q", left)
	}
}

func TestWhatWasStillToForgetIsForgottenAsTheListGoes(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "secrets: [{name: token}]\n", "true\n")
	gone, again := []string{"stream/keys/token", "ping/on-key"}, "program/backup/token"
	store := keepingSecrets(t, a, append(gone, again)...)
	writeFile(t, a.Layout.State(), `{"keychain": ["stream/keys/token", "ping/on-key", "`+again+`"]}`)
	a = asIfBefore(t, a, noSecretsLeftToForget)
	if left := a.Layout.LeftAsIs(); len(left) != 1 || !strings.Contains(left[0], "the keychain is locked") {
		t.Fatalf("with the keychain locked it says %q", left)
	}
	store.locked = false
	a = a.reloaded(t)
	if left := stillStored(t, a, append(gone, again)...); len(left) != 1 || left[0] != again || len(a.Layout.LeftAsIs()) != 0 {
		t.Fatalf("still stored: %q, left %q", left, a.Layout.LeftAsIs())
	}
	if raw := string(ok(os.ReadFile(a.Layout.State()))(t)); strings.Contains(raw, "keychain") {
		t.Fatalf("state.json: %s", raw)
	}
}
