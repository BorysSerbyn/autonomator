//go:build unix

package engine

import (
	"os"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type countedSecrets struct {
	secrets.Store
	mu   sync.Mutex
	gets map[string]int
}

func (s *countedSecrets) Get(key string) (string, error) {
	s.mu.Lock()
	s.gets[key]++
	s.mu.Unlock()
	return s.Store.Get(key)
}

func TestOnePassReadsEachSecretOnce(t *testing.T) {
	a := testApp(t)
	write660(t, a)
	if err := os.Remove(a.Layout.Migrated()); err != nil {
		t.Fatal(err)
	}
	store := &countedSecrets{Store: a.Plugins.Secrets, gets: map[string]int{}}
	b, err := Load(a.Layout.Config(), nil, store)
	if err != nil {
		t.Fatal(err)
	}
	b.OwnState()
	b.OnePass()
	store.gets = map[string]int{}
	status, _ := b.RunFacts()
	for range 3 {
		for _, name := range []string{"backup", "open-meet"} {
			x, err := b.Runnable(name)
			if err != nil {
				t.Fatal(err)
			}
			x.View(b, status, time.Now())
		}
		if _, err := b.Setup(); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.gets) == 0 {
		t.Fatal("no secret was read")
	}
	for key, n := range store.gets {
		if n > 1 {
			t.Errorf("%s read %d times", key, n)
		}
	}
}
