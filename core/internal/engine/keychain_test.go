//go:build unix

package engine

import (
	"errors"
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
	triedByTheDispatcher(t, a, a.graph.keychain().forgetter, func() bool {
		_, err := store.Get("streams/keys/token")
		return errors.Is(err, secrets.ErrNotFound)
	})
}
