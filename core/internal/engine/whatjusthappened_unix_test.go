//go:build unix

package engine

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestACheckThatsAskedForReadsAnewThoughATickWaitsBeforeIt(t *testing.T) {
	var anew []bool
	runs, goesOn := make(chan struct{}), make(chan struct{})
	a, n := testApp(t), &slow{hooks: func(g *graph, n *slow) {
		g.check(n, does("look"), func(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*slow], error) {
			if anew = append(anew, readsAfresh(by)); len(anew) == 1 {
				close(runs)
				<-goesOn
			}
			return nil, nil
		}, every(time.Minute))
	}}
	needed(a, n)
	g := a.graph
	ticks := func(at time.Time) {
		tick := occurrence.Tick{Since: at.Add(-2 * time.Minute), At: at}
		g.sequencer.Takes(t.Context(), sequencer.Event{Stream: theClock, Type: occurrence.Ticked, At: at, Data: tick.Data()})
	}
	ticks(time.Now())
	<-runs
	ticks(time.Now())
	asked := g.sequencer.Follows(t.Context(), aCheck.to(n)...)
	close(goesOn)
	if err := asked(t.Context()); err != nil || !slices.Equal(anew, []bool{false, true}) {
		t.Fatalf("it read anew: %v, %v", anew, err)
	}
}

func TestAKeyStoredForAProviderThatNeededOneShowsItsModelsAtOnce(t *testing.T) {
	a, was := testApp(t), whatItServes
	const at = "https://models.example/v1"
	whatItServes = func(context.Context, llm.ServesModels, ...string) llm.Served {
		if _, stored, _ := secrets.Lookup(a.Plugins.Secrets, api.SecretKey("mine", at)); !stored {
			return llm.Served{NeedsKey: true}
		}
		return llm.Served{Listed: true, Models: []llm.ServedModel{{ID: "small"}}}
	}
	t.Cleanup(func() { whatItServes = was })
	listen(t, a)
	addProvider(t, a, "mine", map[string]string{"url": at, "model": "small"})
	on := a.graph.provider("mine")
	worked(t, a.graph.says(t.Context(), theModels.to(on)))
	if !on.served.Load().Value.NeedsKey {
		t.Fatalf("it serves %+v, so this tests nothing", on.served.Load().Value)
	}
	signIn(t, ownOf(a), "mine")
	if is := on.served.Load().Value; !is.Listed {
		t.Fatalf("once its key is stored: %+v", is)
	}
}

func TestAskingForTheUsageChecksNoProvider(t *testing.T) {
	a := testApp(t)
	p := listen(t, a)
	p.sequencer.Going.Wait()
	var ran sync.Map
	p.sequencer.Stands = func(h sequencer.Hook) bool {
		ran.Store(h.Name(), true)
		return a.graph.stands(h)
	}
	ok(asked(a).Usage(t.Context(), ""))(t)
	p.sequencer.Going.Wait()
	if _, counts := ran.Load("read how much of the provider " + testProvider + " is used"); !counts {
		t.Error("the usage wasn't read")
	}
	for name := range ran.Range {
		if strings.HasPrefix(name.(string), "check ") || strings.HasPrefix(name.(string), "ask ") {
			t.Errorf("it set off: %s", name)
		}
	}
}

func TestOnceACommandChangedADatasetsFilesItsDatasetIsReadAgain(t *testing.T) {
	a := testApp(t)
	listen(t, a)
	src := filepath.Join(t.TempDir(), datasets.File)
	writeFile(t, src, "version: 1\nfiles:\n  day: {path: days/*.json, keep: forever, schema: {type: object}}\n")
	ok(ownOf(a).Add(t.Context(), Datasets, "days", src, false))(t)
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	n := a.graph.at(Datasets, "days").(*Dataset)
	worked(t, asked(a).WriteDatasetFile(t.Context(), "days", "days/mon.json", []byte(`{}`)))
	if held := n.files.Load().held; held == nil || held.Empty {
		t.Fatalf("once the command is done, it holds: %+v", held)
	}
}

type neverAnswers struct {
	secrets.Store
	to      string
	asked   atomic.Bool
	answers chan struct{}
}

func (s *neverAnswers) Get(key string) (string, error) {
	if key == s.to {
		s.asked.Store(true)
		<-s.answers
	}
	return s.Store.Get(key)
}

func TestAKeyringThatNeverAnswersHoldsUpNeitherTheStreamsNorARunThatDoesntNeedIt(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nsecrets: [{name: token}]\n", "true\n")
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "echo '{\"id\":\"1\",\"type\":\"meeting.started\"}'\nexec sleep 100\n")
	addOnEvents(t, a, "notes", "hook.yaml", recordingHook, "cat >> got.jsonl\n")
	setEnabled(t, a, "notes", true)
	a.graph.savedAtStop()
	keyring := &neverAnswers{Store: a.Plugins.Secrets, to: SecretKey((&hookStore{}).secretPrefix(), "backup", "token"), answers: make(chan struct{})}
	a.Plugins.Secrets = keyring
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx, nil) }()
	t.Cleanup(func() {
		close(keyring.answers)
		stop()
		worked(t, <-done)
	})
	eventually(t, "what its stream says isn't run for", func() bool { return len(gotEvents(a, "notes")) == 1 })
	if !keyring.asked.Load() {
		t.Error("the keyring was never asked, so this tests nothing")
	}
}
