//go:build unix

package engine

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

var aMinuteWentBy = looper.Event{Stream: string(looper.ItsTime), Says: time.Minute}

func TestACheckThatsAskedForReadsAnewThoughATickWaitsBeforeIt(t *testing.T) {
	var anew []bool
	runs, goesOn := make(chan struct{}), make(chan struct{})
	a, n := testApp(t), &slow{hooks: func(g *graph, n *slow) {
		g.checks(n, wherever, looper.Does("look"), func(_ context.Context, by looper.Fired) (looper.Change[*slow], error) {
			if by.Events[0].JustSubscribed() {
				return nil, nil
			}
			if anew = append(anew, readsAfresh(by)); len(anew) == 1 {
				close(runs)
				<-goesOn
			}
			return nil, nil
		}, everyMinute)
	}}
	needed(a, n)
	g := a.graph
	looksByTheClock(t, g)
	g.Heard(t.Context(), aMinuteWentBy)
	<-runs
	g.Heard(t.Context(), aMinuteWentBy)
	asked := g.Follows(t.Context(), aCheck.to(n)...)
	close(goesOn)
	if err := asked(t.Context()); err != nil || !slices.Equal(anew, []bool{false, true}) {
		t.Fatalf("it read anew: %v, %v", anew, err)
	}
}

func TestOnlyWhoNeedsTheTimeHearsEachTickThatCameMeanwhile(t *testing.T) {
	var times, looks []looper.Event
	runs, goesOn := make(chan struct{}, 2), make(chan struct{})
	hears := func(all *[]looper.Event) looper.Reading[*slow] {
		return func(_ context.Context, by looper.Fired) (looper.Change[*slow], error) {
			if by.Events[0].JustSubscribed() {
				return nil, nil
			}
			if *all = append(*all, by.Events...); len(*all) == 1 {
				runs <- struct{}{}
				<-goesOn
			}
			return nil, nil
		}
	}
	a := testApp(t)
	needed(a, &slow{hooks: func(g *graph, n *slow) {
		looper.Sensor(n, looper.Does("keep the time"), hears(&times), clockTicks.Any())
		g.looksEvery(n, wherever, looper.Does("look"), hears(&looks), everyMinute)
	}})
	looksByTheClock(t, a.graph)
	at := time.Now()
	for i := range 4 {
		tick := occurrence.Tick{Since: at, At: at.Add(2 * time.Minute)}
		at = tick.At
		a.graph.Heard(t.Context(), append(clockTicks.Saying(tick), aMinuteWentBy)...)
		if i == 0 {
			<-runs
			<-runs
		}
	}
	close(goesOn)
	a.graph.Going.Wait()
	if len(times) != 4 || len(looks) != 2 {
		t.Errorf("the one that needs the time heard %d ticks of 4, and the one that looks again was told %d times, not 2", len(times), len(looks))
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
	p.a.graph.Going.Wait()
	var ran sync.Map
	p.a.graph.inside().BeforeEach(func(h *looper.Hook) {
		ran.Store(h.Name(), true)
	})
	ok(asked(a).Usage(t.Context(), ""))(t)
	p.a.graph.Going.Wait()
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

func TestReadingADatasetGoesByItsLastCheck(t *testing.T) {
	a, src := testApp(t), filepath.Join(t.TempDir(), datasets.File)
	listen(t, a)
	writeFile(t, src, "version: 1\nfiles: {day: {path: '*.json', keep: forever, schema: {type: object}}}\n")
	ok(ownOf(a).Add(t.Context(), Datasets, "days", src, false))(t)
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	n := a.graph.at(Datasets, "days").(*Dataset)
	list := func() error {
		_, err := (&datasetFilesListed{Dataset: "days"}).answer(t.Context(), a.graph)
		return err
	}
	worked(t, asked(a).WriteDatasetFile(t.Context(), "days", "mon.json", []byte(`{}`)))
	worked(t, list())
	must(t, a.graph.apply(&changeOf[*Dataset]{n, func(w looper.Write, n *Dataset) error { n.files.Store(w, nil); return nil }}))
	if err := list(); err == nil || n.files.Load() != nil {
		t.Errorf("not checked yet, and reading it says %v, its files read as %+v", err, n.files.Load())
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

func TestAnEarlierReadingHidesNoCheckThatFailedSince(t *testing.T) {
	gone, stop := context.WithCancel(t.Context())
	stop()
	now := time.Now()
	for what, reads := range map[string]func(t *testing.T) (h *looper.Hook, asked []looper.Event, breaks func()){
		"a plugin": func(t *testing.T) (*looper.Hook, []looper.Event, func()) {
			mail := addPlugin(t, testApp(t), "mail", "command: \"false\"\n")
			sets(mail.g, func(w looper.Write) {
				mail.reach.Store(w, &pluginReach{of: mail.definition.Load(), ran: mail.runs(), builtAt: builtAt(mail.runs()), listed: true, at: now})
			})
			return mail.checker, aCheck.to(mail), func() {}
		},
		"a provider's usage": func(t *testing.T) (*looper.Hook, []looper.Event, func()) {
			a := testApp(t)
			addProvider(t, a, "mine", map[string]string{"url": "https://api.anthropic.com"})
			mine, was := a.graph.provider("mine"), measureUsage
			t.Cleanup(func() { measureUsage = was })
			must(t, sensedNow(a, mine, mine.readsItsUsage))
			return mine.usageReader.Hook, theUsage.to(mine), func() {
				measureUsage = func(context.Context, *providerNode, usageAsked) (usage.Measured, error) {
					return usage.Measured{}, errors.New("no answer")
				}
			}
		},
		"the MCP endpoint": func(t *testing.T) (*looper.Hook, []looper.Event, func()) {
			home := t.TempDir()
			for _, folder := range []string{"HOME", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR"} {
				t.Setenv(folder, home)
			}
			a := withGraph(NewApp(LayoutOf(ok(config.DefaultPath())(t)), secrets.NewMemory()))
			endsBeforeItsFolder(t, a.graph)
			addProvider(t, a, "claude-code", nil)
			n := a.graph.mcpEndpoint()
			must(t, a.graph.apply(&changeOf[*mcpEndpoint]{n, func(w looper.Write, n *mcpEndpoint) error { return n.servedAt.Holds(w, "http://127.0.0.1:1/mcp") }}))
			must(t, sensedNow(a, n, n.readMCPEndpoint))
			return n.checker, aCheck.to(n), func() { writeFile(t, filepath.Join(home, ".claude.json"), "{") }
		},
	} {
		t.Run(what, func(t *testing.T) {
			h, asked, breaks := reads(t)
			fires := func(evs ...looper.Event) string {
				_ = h.Of().(thing).tendedBy().g.inside().FiresUnder(gone, h, evs...)
				return h.Failed()
			}
			breaks()
			if failed := fires(aMinuteWentBy); failed != "" {
				t.Fatalf("it's read again though its reading stands: %s", failed)
			}
			if fires(asked...) == "" {
				t.Fatal("the check didn't fail")
			}
			if fires(aMinuteWentBy) == "" {
				t.Error("a tick makes it well again")
			}
		})
	}
}
