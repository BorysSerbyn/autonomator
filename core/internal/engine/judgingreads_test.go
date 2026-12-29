//go:build unix

package engine

import (
	"os"
	"sync"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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
	if err := providers.Write(a.Layout.Providers(), "mine", map[string]string{"url": "http://localhost:1/v1"}); err != nil {
		t.Fatal(err)
	}
	store := &countedSecrets{Store: a.Plugins.Secrets, gets: map[string]int{}}
	b := NewApp(a.Layout, store)
	withGraph(b)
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
		if _, err := setupOf(b.graph); err != nil {
			t.Fatal(err)
		}
		if _, err := b.graph.statusNow(); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.gets) > 0 {
		t.Fatalf("judging read secrets: %v", store.gets)
	}
}

func TestJudgingAPromptOnTheAPIReadsNoSecret(t *testing.T) {
	a := testApp(t)
	useModel(t, a, &fakeModel{})
	addOnEvents(t, a, "sorter", "sorter.prompt", "---\nmodel: openai/some-model\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	if err := (settings.Store{Path: a.Layout.Config()}).Set("llm.backend", "mine"); err != nil {
		t.Fatal(err)
	}
	if err := providers.Write(a.Layout.Providers(), "mine", map[string]string{"url": "http://localhost:1/v1"}); err != nil {
		t.Fatal(err)
	}
	store := &countedSecrets{Store: a.Plugins.Secrets, gets: map[string]int{}}
	b := NewApp(a.Layout, store)
	withGraph(b)
	if err := b.graph.run(t.Context(), b.graph.chosenProvider().checker); err != nil || len(store.gets) == 0 {
		t.Fatalf("the backend's check read no key: %v", err)
	}
	store.gets = map[string]int{}
	if _, err := b.graph.statusNow(); err != nil || len(store.gets) > 0 {
		t.Fatalf("judging read secrets: %v %v", store.gets, err)
	}
}
