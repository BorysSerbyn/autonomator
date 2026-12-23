//go:build unix

package engine

import (
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type lockedSecrets struct {
	secrets.Store
	mu     sync.Mutex
	locked int
}

func (s *lockedSecrets) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked > 0 {
		s.locked--
		return errors.New("the keychain is locked")
	}
	return s.Store.Delete(key)
}

func TestASecretTheKeychainRefusedToDeleteIsDeletedOnceItCan(t *testing.T) {
	a := testApp(t)
	was := secretsRetry
	secretsRetry = time.Millisecond
	t.Cleanup(func() { secretsRetry = was })
	store := &lockedSecrets{Store: a.Plugins.Secrets, locked: 2}
	a.Plugins.Secrets = store
	if err := store.Set("streams/keys/token", "t"); err != nil {
		t.Fatal(err)
	}
	if err := a.graph.loop.apply(&secretsDropped{Keys: []string{"streams/keys/token"}}); err != nil {
		t.Fatal(err)
	}
	triedByTheDispatcher(t, a, a.graph.keychain().keeper, func() bool {
		_, err := store.Get("streams/keys/token")
		return errors.Is(err, secrets.ErrNotFound)
	})
}

func TestASecretIsToForgetUntilTheKeychainLacksIt(t *testing.T) {
	a := testApp(t)
	for _, key := range []string{"streams/keys/token", "streams/mail/token"} {
		if err := a.graph.loop.apply(&secretsDropped{Keys: []string{key}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Plugins.Secrets.Set("streams/keys/token", "still there"); err != nil {
		t.Fatal(err)
	}
	if err := sensedNow(a, readSecretsToForget); err != nil {
		t.Fatal(err)
	}
	if left := a.reloaded(t).graph.keychain().left(); !slices.Equal(left, []string{"streams/keys/token"}) {
		t.Fatalf("still to forget: %q", left)
	}
	if err := a.Plugins.Secrets.Delete("streams/keys/token"); err != nil {
		t.Fatal(err)
	}
	if err := sensedNow(a, readSecretsToForget); err != nil {
		t.Fatal(err)
	}
	if raw := string(ok(os.ReadFile(a.Layout.State()))(t)); strings.Contains(raw, "keychain") {
		t.Fatalf("state.json: %s", raw)
	}
}

func TestDeletingOneThingLeavesTheSecretsOfAnotherMadeAgainByHand(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "foo", "schedule: \"0 9 * * *\"\n")
	writePrompt(t, a, "bar", "schedule: \"0 9 * * *\"\n")
	key := SecretKey("automation", "foo", "token")
	if err := a.graph.loop.apply(&secretsDropped{Keys: []string{key}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Delete(Hooks, "foo"); err != nil {
		t.Fatal(err)
	}
	writePrompt(t, a, "foo", "schedule: \"0 9 * * *\"\n")
	a.Reread()
	told(t, a)
	if err := a.Plugins.Secrets.Set(key, "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Delete(Hooks, "bar"); err != nil {
		t.Fatal(err)
	}
	if v, err := a.Plugins.Secrets.Get(key); err != nil || v != "new" {
		t.Fatalf("foo's secret after bar was deleted: %q, %v", v, err)
	}
}
