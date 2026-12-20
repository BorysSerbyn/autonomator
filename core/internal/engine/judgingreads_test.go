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

func TestJudgingReadsNoSecret(t *testing.T) {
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
	loaded(b)
	if len(store.gets) == 0 {
		t.Fatal("loading read no secret")
	}
	store.gets = map[string]int{}
	for range 3 {
		for _, name := range []string{"backup", "open-meet"} {
			x, err := b.InstalledAutomation(name)
			if err != nil {
				t.Fatal(err)
			}
			viewOf(t, b, x)
		}
		if _, err := b.Setup(); err != nil {
			t.Fatal(err)
		}
		if _, err := b.graph.status(time.Now(), StatusQuery{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.gets) > 0 {
		t.Fatalf("judging read secrets: %v", store.gets)
	}
}
