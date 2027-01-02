//go:build unix

package engine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func drawnWhole(t *testing.T, w watched) string {
	t.Helper()
	return string(ok(json.MarshalIndent(struct {
		Until    time.Time
		All, Own *runstatus.Snapshot
	}{w.until, w.whole.all.drawn().Snapshot, w.whole.own.drawn().Snapshot}, "", " "))(t))
}

func everythingFollowed(t *testing.T, g *graph) (pushed, now string) {
	t.Helper()
	if last, _ := g.watching.last(); last != nil {
		pushed, now = drawnWhole(t, last.watched), drawnWhole(t, ok(g.statusNow())(t))
	}
	of := g.theApp()
	hooks, hooksNow := followedNow[*RowsWithRemotes[HookFacts], runstatus.Whose, *RowsWithRemotes[HookFacts]](t, g, askAutomations, of.hookRows)
	streams, streamsNow := followedNow[*RowsWithRemotes[StreamFacts], runstatus.Whose, *RowsWithRemotes[StreamFacts]](t, g, askStreams, of.streamRows)
	updates, updatesNow := followedNow[*updatesStand, struct{}, *UpdateFacts](t, g, askUpdates, g.appUpdate().stands)
	setup, setupNow := followedNow[*ToSetUp, struct{}, *ToSetUp](t, g, askSetup, g.theApp().toSetUp)
	remotes, remotesNow := followedNow[*AsOf[[]runstatus.Remote], struct{}, *AsOf[[]runstatus.Remote]](t, g, askRemotes, g.theApp().remotes)
	return pushed + hooks + streams + updates + setup + remotes, now + hooksNow + streamsNow + updatesNow + setupNow + remotesNow
}

func followedNow[V comparable, Q, Part any](t *testing.T, g *graph, what string, is *evaluating.Output[V]) (pushed, now string) {
	t.Helper()
	drawn := func(is V) string { return "\n" + what + string(ok(json.MarshalIndent(is, "", " "))(t)) }
	last, _ := g.followables[what].(*followed[V, Q, Part]).last()
	return drawn(last), drawn(ok(outputNow(g, is))(t))
}

func firstDifference(a, b string) string {
	as, bs := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(as), len(bs)) {
		if as[i] != bs[i] {
			from := max(0, i-12)
			return "pushed:\n" + strings.Join(as[from:min(len(as), i+4)], "\n") + "\nworked out now:\n" + strings.Join(bs[from:min(len(bs), i+4)], "\n")
		}
	}
	return "one says more than the other"
}

type trier struct {
	leafOfTheApp
	tending
	fails, breaks error
	judged        int
}

func (*trier) Key() string  { return "trier" }
func (*trier) Name() string { return "trier" }

func (n *trier) tend(g *graph) {
	g.sensor(n, does("try"), func(context.Context, *App, sequencer.Fired) (ownChange[*trier], error) { return nil, n.fails }, onStream("tries"))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), func(hooks hooksGo) statustree.Verdict {
		if n.judged++; n.breaks != nil {
			panic(n.breaks)
		}
		return judgesNothing(hooks)
	}))
}

func worked(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestWhatsPushedIsWhatsWorkedOutFromTheState(t *testing.T) {
	a := testApp(t)
	tries := needed(a, &trier{})
	p := pipelineOf(t, a)
	tick := ticksOn(t, p)
	now := time.Now().Truncate(time.Second)
	tick(now)
	g := a.graph
	apply := func(m Mutation) {
		t.Helper()
		worked(t, g.writer.apply(m))
	}
	file := func(path, is string) func() {
		return func() {
			writeFile(t, path, is)
			told(t, a)
		}
	}
	gone := func(path string) func() {
		return func() {
			worked(t, os.RemoveAll(path))
			told(t, a)
		}
	}
	hears := func(h remote.Heard) func() {
		return func() {
			var data map[string]any
			worked(t, json.Unmarshal(ok(json.Marshal(h))(t), &data))
			worked(t, ranOn(g, g.remoteNode("homelab").sensors[0], eventsOn("", occurrence.Observed{ID: h.Type, Type: h.Type, Data: data, At: now})...))
		}
	}
	remotes := &runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthOK, Idling: true}, Below: []string{"automation:backup"}},
		{Key: "automation:backup", Name: "backup", Status: runstatus.NodeStatus{Health: runstatus.HealthOK, Idling: true}},
	}}
	var held *appsClaimed
	var was string
	for _, c := range []struct {
		what string
		do   func()
	}{
		{"it starts", func() {}},
		{"an automation is added", func() {
			writeUntrusted(t, a, "standup", "autonomator.schedule: \"20 * * * *\"\nautonomator.staleness: 1m\nautonomator.each-run: stands-alone\n")
		}},
		{"it's trusted", func() { worked(t, a.TrustNow("standup")) }},
		{"it's paused", func() { setEnabled(t, a, "standup", false) }},
		{"it's resumed", func() { setEnabled(t, a, "standup", true) }},
		{"an automation uses a plugin that isn't installed", func() {
			writePrompt(t, a, "sheet", "autonomator.schedule: \"40 * * * *\"\nautonomator.servers: [cal]\n")
		}},
		{"the plugin is added", file(Plugins.file(a.Layout, "cal"), "command: ./cal\n")},
		{"another plugin is added", file(Plugins.file(a.Layout, "mail"), "command: ./mail\n")},
		{"the automation moves to the other", func() {
			writePrompt(t, a, "sheet", "autonomator.schedule: \"40 * * * *\"\nautonomator.servers: [mail]\n")
		}},
		{"that plugin's file breaks", file(Plugins.file(a.Layout, "mail"), "command: [\n")},
		{"that plugin's file is mended", file(Plugins.file(a.Layout, "mail"), "command: ./mail\n")},
		{"that plugin is removed", gone(filepath.Dir(Plugins.file(a.Layout, "mail")))},
		{"a stream is added", func() {
			addStream(t, a, "events", "executable: ./watch\nmode: live\n", "exec sleep 60\n")
		}},
		{"something listens to it", func() {
			addOnEvents(t, a, "on-event", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: events}\n", "true\n")
		}},
		{"it fails", func() { apply(&streamReading{Name: "events", Read: streams.Read{Failed: said.T("it broke"), At: now}}) }},
		{"it works again", func() { apply(&dismissedStreamError{"events"}) }},
		{"a run ends", func() {
			recordRan(t, a, "standup", runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeFailed, Reason: "it broke"})
		}},
		{"only time passes", func() { tick(now.Add(30 * time.Second)) }},
		{"a time passes that nothing ran at", func() {
			apply(&changeOf[*automation]{g.automation("standup"), func(w state.Write, n *automation) error { n.trusted.Store(w, nil); return nil }})
			tick(now.Add(61 * time.Minute))
			tick(now.Add(2 * time.Hour))
		}},
		{"a gap is noted", func() {
			sets(g, func(w state.Write) {
				_, err := g.automation("standup").history().files(w, wasPassedOver(occurrence.At("standup", occurrence.OnEvent, now.Add(-24*time.Hour))).asALine())
				worked(t, err)
			})
		}},
		{"it catches up", func() {
			apply(&catchUpRequested{Name: "standup", At: now})
		}},
		{"an installed stream takes the place of the app's own", func() {
			addOnEvents(t, a, "on-ping", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: pings}\n", "true\n")
			writeFile(t, Streams.file(a.Layout, "pings"), "executable: ./watch\nmode: live\n")
			told(t, a)
		}},
		{"a hook comes into force", func() {
			apply(&changeOf[*dataFolder]{g.dataFolder(), func(w state.Write, n *dataFolder) error {
				return n.newer.Holds(w, errors.New("a newer version converted it"))
			}})
		}},
		{"a setting is changed", func() { _, err := asked(a).SetSetting("automations.standup.timeout", "7m"); worked(t, err) }},
		{"a sensor hangs", func() {
			apply(&changeOf[*dataFolder]{g.dataFolder(), func(w state.Write, n *dataFolder) error {
				return n.stuck.Holds(w, stuckHooks{n.looker.Name(): time.Minute})
			}})
		}},
		{"a hook fails", func() {
			tries.fails = errors.New("it broke")
			_ = ranByHand(a, tries.hooks[0])
		}},
		{"a remote is added", func() {
			worked(t, remote.Write(a.Layout.Remotes(), "homelab", remote.Address{Destination: "me@homelab", Command: "autono"}))
			told(t, a)
		}},
		{"it says how it is", func() {
			hears(remote.Heard{Message: remote.Message{Type: "connected"}})()
			hears(remote.Heard{Message: remote.Message{Type: "status", Status: remotes}})()
		}},
		{"it can't be reached", hears(remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "timed out"})},
		{"it's removed", gone(remote.Path(a.Layout.Remotes(), "homelab"))},
		{"an app is added", func() { addApp(t, a, "photos", "true", "true", true) }},
		{"an app is held closed", func() {
			held = &appsClaimed{by: g.automation("sheet"), hold: []*ExternalApp{g.externalApp("photos")}}
			apply(held)
		}},
		{"it's let go", func() { apply(appsReleased{held}) }},
		{"the stream prints an event", func() {
			apply(&streamReading{Name: "events", Read: streams.Read{Events: []occurrence.Observed{{ID: "1", Type: "x", Stream: "events", At: now}}, At: now}})
		}},
		{"a newer release is out", func() { apply(&releaseRead{update.Reading{At: now, Latest: "v99.0.0"}}) }},
		{"midnight passes", func() { y, m, d := now.Date(); tick(time.Date(y, m, d+1, 0, 0, 1, 0, time.Local)) }},
		{"the automation is removed", gone(promptPath(a.Layout, "sheet", ""))},
	} {
		c.do()
		var pushed, now string
		for deadline := time.Now().Add(5 * time.Second); (pushed == was || pushed != now) && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			pushed, now = everythingFollowed(t, g)
		}
		if pushed == was {
			t.Fatalf("%s: nothing was pushed", c.what)
		}
		if pushed != now {
			t.Fatalf("%s: what was pushed isn't what's so: %s", c.what, firstDifference(pushed, now))
		}
		until(t, c.what+": the evaluators to be subscribed to their inputs", func() bool { return len(listsDiffer(g)) == 0 })
		was = pushed
	}
}

func shownRight(t *testing.T, a *App, what string, is func(*pushedStatus) bool) *pushedStatus {
	t.Helper()
	var last *pushedStatus
	until(t, what, func() bool {
		last, _ = a.graph.watching.last()
		return last != nil && is(last)
	})
	return last
}

func theLog(t *testing.T) (soFar func() string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "daemon.log")
	file, was := ok(os.Create(path))(t), os.Stderr
	goesTo := func(to *os.File) {
		logging.Lock()
		defer logging.Unlock()
		os.Stderr = to
	}
	goesTo(file)
	t.Cleanup(func() { goesTo(was); _ = file.Close() })
	return func() string { return string(ok(os.ReadFile(path))(t)) }
}

func TestAStatusThatCantBeWorkedOutIsShownNoMoreUntilItCan(t *testing.T) {
	logged := theLog(t)
	a := testApp(t)
	tries := needed(a, &trier{})
	writePrompt(t, a, "standup", "autonomator.schedule: \"20 * * * *\"\n")
	tick := ticksOn(t, pipelineOf(t, a))
	now := time.Now().Truncate(time.Second)
	tick(now)
	validFor := func(at time.Time) func(*pushedStatus) bool {
		return func(is *pushedStatus) bool { return is.until.Equal(at.Add(HeartbeatTTL)) }
	}
	shownRight(t, a, "shown", validFor(now))
	fails := func(why, asSaid error) {
		tries.breaks, tries.fails = why, asSaid
		_ = ranByHand(a, tries.hooks[0])
		a.graph.sequencer.Going.Wait()
	}
	fails(errors.New("a bug"), errors.New("it broke"))
	tick(now.Add(time.Minute))
	a.graph.sequencer.Going.Wait()
	if is, still := a.graph.watching.last(); still {
		t.Fatalf("a status was still shown, valid until %s", is.until)
	}
	if _, err := asked(a).Status(t.Context(), StatusQuery{}); err == nil || !strings.Contains(err.Error(), "a bug") {
		t.Fatalf("asked for the status: %v", err)
	}
	setEnabled(t, a, "standup", false)
	a.graph.sequencer.Going.Wait()
	const paused = "status: automation:standup attention → none"
	if strings.Contains(logged(), paused) {
		t.Fatalf("logged from a status there wasn't: %s", logged())
	}
	fails(nil, errors.New("it broke otherwise"))
	shownRight(t, a, "shown again", validFor(now.Add(time.Minute)))
	until(t, "what changed meanwhile to be logged", func() bool { return strings.Contains(logged(), paused) })
}

func TestAChangeWorksOutOnlyWhatDependsOnIt(t *testing.T) {
	a := testApp(t)
	tries := needed(a, &trier{})
	writePrompt(t, a, "standup", "autonomator.schedule: \"20 * * * *\"\n")
	tick := ticksOn(t, pipelineOf(t, a))
	now := time.Now().Truncate(time.Second)
	tick(now)
	a.graph.sequencer.Going.Wait()
	was := tries.judged
	writePrompt(t, a, "sheet", "autonomator.schedule: \"40 * * * *\"\nautonomator.servers: [cal]\n")
	setEnabled(t, a, "standup", false)
	recordRan(t, a, "standup", runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeFailed, Reason: "it broke"})
	tick(now.Add(time.Minute))
	a.graph.sequencer.Going.Wait()
	if tries.judged != was {
		t.Errorf("changes of other things judged it %d times", tries.judged-was)
	}
	tries.fails = errors.New("it broke")
	_ = ranByHand(a, tries.hooks[0])
	a.graph.sequencer.Going.Wait()
	if tries.judged != was+1 {
		t.Errorf("a change of its own judged it %d times, not once", tries.judged-was)
	}
}

func TestTheStatusAndTheListAreGreyUntilEverythingIsHeard(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "standup", "")
	worked(t, a.TrustNow("standup"))
	listedAs := func() runstatus.Health { return ok(asked(a).ListHooks(runstatus.Whose{}))(t).Rows[0].Health }
	p := newPipeline(t.Context(), a)
	t.Cleanup(p.stop)
	greyNow := func(is *wholeStatus) bool { return is.all.drawn().Nodes[0].Status.Health == runstatus.HealthNone }
	if is := ok(a.graph.statusNow())(t); !greyNow(is.whole) {
		t.Fatal("it isn't grey before the app has started")
	}
	worked(t, a.graph.begins(t.Context())(t.Context()))
	ticksOn(t, p)(time.Now())
	if is := ok(a.graph.statusNow())(t); !greyNow(is.whole) || listedAs() != runstatus.HealthNone {
		t.Fatalf("it isn't grey before everything was heard, or the list isn't: %q", listedAs())
	}
	shownRight(t, a, "shown grey", func(is *pushedStatus) bool { return greyNow(is.whole) })
	a.graph.hasHeardAll()
	if is := ok(a.graph.statusNow())(t); greyNow(is.whole) || listedAs() == runstatus.HealthNone {
		t.Fatalf("it's still grey once everything was heard, or the list is: %q", listedAs())
	}
	shownRight(t, a, "shown as it is", func(is *pushedStatus) bool { return !greyNow(is.whole) })
}

type followsItself struct {
	leafOfTheApp
	tending
	leads, follows state.Value[int]
	mu             sync.Mutex
	apart          []string
	last           int
}

func (*followsItself) Key() string  { return "follows itself" }
func (*followsItself) Name() string { return "follows itself" }

func (n *followsItself) tend(g *graph) {
	asIs := func(is *int) int { return *cmp.Or(is, new(int)) }
	g.controller(n, does("follow"), func(context.Context, *App, tryAgain) (ownChange[*followsItself], error) {
		to := asIs(n.leads.Load())
		if to == asIs(n.follows.Load()) {
			return nil, nil
		}
		return func(w state.Write, n *followsItself) error { return n.follows.Holds(w, to) }, nil
	}, changeTo(n))
	leads := g.evaluator(n, "what leads", evaluating.Of1(&n.leads, asIs))
	follows := g.evaluator(n, "what follows", evaluating.Of1(&n.follows, asIs))
	further := g.evaluator(n, "what follows, a step further", evaluating.Of1(follows, func(is int) int { return is }))
	compares := func(leads, follows int) int {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.last = leads; leads != follows {
			n.apart = append(n.apart, fmt.Sprintf("%d and %d", leads, follows))
		}
		return leads
	}
	g.evaluator(n, "both, from evaluators", evaluating.Of2(leads, further, compares))
	g.evaluator(n, "both, from the state", evaluating.Of2(&n.leads, &n.follows, func(leads, follows *int) int { return compares(asIs(leads), asIs(follows)) }))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func TestNothingIsWorkedOutFromAHalfFinishedChange(t *testing.T) {
	a := testApp(t)
	n := needed(a, &followsItself{})
	pipelineOf(t, a)
	const changes = 500
	for i := range changes {
		worked(t, a.graph.writer.apply(&changeOf[*followsItself]{n, func(w state.Write, n *followsItself) error { return n.leads.Holds(w, i+1) }}))
	}
	a.graph.sequencer.Going.Wait()
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.apart) > 0 || n.last != changes {
		t.Fatalf("it ended on %d, and was worked out %d times from what didn't match, such as %s", n.last, len(n.apart), strings.Join(n.apart[:min(3, len(n.apart))], ", "))
	}
}

type tellsAndStays struct{ told, stays chan struct{} }

func (tellsAndStays) Name() string { return "tells" }

func (m tellsAndStays) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	for _, tool := range j.Tools {
		if tool.Name == NotifyTool {
			<-m.told
			if res, err := tool.Call(ctx, map[string]any{"title": "Halfway", "body": "there"}); err != nil || res.IsError {
				return nil, fmt.Errorf("it couldn't notify: %+v %w", res, err)
			}
		}
	}
	<-m.stays
	return &llm.Output{Text: "ok"}, nil
}

func TestANotificationSentDuringARunIsPushedAtOnceAndNothingElseIs(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "scout", "tools: [notify_me]\n")
	m := tellsAndStays{told: make(chan struct{}), stays: make(chan struct{})}
	useModel(t, a, m)
	p := listen(t, a)
	askedToRun(a, "scout")
	waitOutcome(t, a, "scout", runstatus.OutcomeRunning)
	if err := a.graph.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	heard := make(chan *notifications.File, 10)
	go func() {
		_ = a.graph.notifications.follow(t.Context(), argsFor(notifications.Which{}), func(part any, _ error) error {
			heard <- part.(*notifications.File)
			return nil
		})
	}()
	if f := <-heard; len(f.Notifications) != 0 {
		t.Fatalf("before it's sent: %+v", f.Notifications)
	}
	before := shownRight(t, a, "the run and its provider to be shown", func(is *pushedStatus) bool {
		all := is.whole.all.drawn()
		return !all.Head().Status.Idling && all.Rows[0].LastRun.Backend != ""
	})
	close(m.told)
	select {
	case f := <-heard:
		if len(f.Notifications) != 1 || f.Notifications[0].Title != "Halfway" {
			t.Errorf("pushed %+v", f.Notifications)
		}
	case <-time.After(5 * time.Second):
		t.Error("the run goes on, and what it sent wasn't pushed")
	}
	if now, _ := a.graph.watching.last(); now.whole != before.whole {
		t.Error("the status changed too")
	}
	close(m.stays)
	p.sequencer.Going.Wait()
}

func TestAFollowerHearsWhyThereIsNothingAndThenOnlyWhatsNewToIt(t *testing.T) {
	a := testApp(t)
	pipelineOf(t, a)
	g := a.graph
	follows := func(what string, whose runstatus.Whose) (next func() (any, error)) {
		heard, none := make(chan any), make(chan error)
		go func() {
			_ = g.followables[what].follow(t.Context(), argsFor(whose), func(part any, why error) error {
				if why != nil {
					none <- why
				} else {
					heard <- part
				}
				return nil
			})
		}()
		return func() (any, error) {
			t.Helper()
			select {
			case part := <-heard:
				return part, nil
			case why := <-none:
				return nil, why
			case <-time.After(5 * time.Second):
				t.Fatal("nothing was pushed")
				return nil, nil
			}
		}
	}
	theirs, own := follows(askNotifications, runstatus.Whose{Remote: "homelab"}), follows(askAutomations, runstatus.Whose{Own: true})
	if _, why := theirs(); why == nil || !strings.Contains(why.Error(), "homelab") {
		t.Fatalf("a remote there isn't: %v", why)
	}
	_ = ok(own())(t)
	worked(t, remote.Write(a.Layout.Remotes(), "homelab", remote.Address{Destination: "me@homelab", Command: "autono"}))
	told(t, a)
	until(t, "the lists to name the remote", func() bool {
		last, _ := g.followables[askAutomations].(*followed[*RowsWithRemotes[HookFacts], runstatus.Whose, *RowsWithRemotes[HookFacts]]).last()
		return len(last.Remotes) == 1
	})
	writePrompt(t, a, "standup", "")
	told(t, a)
	if rows := ok(own())(t).(*RowsWithRemotes[HookFacts]).Rows; len(rows) != 1 {
		t.Fatalf("its own rows came again though only a remote was added: %+v", rows)
	}
	if part, why := theirs(); why != nil {
		t.Fatalf("the remote was added, and it got %v, %v", part, why)
	}
}

func TestABurstIsFollowedAsOneGo(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "notes", "program.yaml", recordingHook, "read ev; echo \"$ev\" >> got.jsonl; sleep 0.02; case \"$ev\" in *m5*) exit 1;; esac\n")
	setEnabled(t, a, "notes", true)
	p := listen(t, a)
	p.sequencer.Going.Wait()
	var shown atomic.Int32
	began := make(chan struct{})
	go func() {
		_ = a.graph.watching.follow(t.Context(), argsFor(StatusQuery{Detail: runstatus.DetailAll}), func(any, error) error {
			if shown.Add(1) == 1 {
				close(began)
			}
			return nil
		})
	}()
	<-began
	const events = 10
	var burst []occurrence.Observed
	for i := range events {
		burst = append(burst, event(fmt.Sprintf("m%d", i+1), "meeting.started", time.Now()))
	}
	hear(p, "cal", burst...)
	if ran := gotEvents(a, "notes"); len(ran) != events {
		t.Fatalf("it ran for %q", ran)
	}
	if n := shown.Load() - 1; n == 0 || n > events {
		t.Errorf("%d updates for a burst of %d, each run of which follows the one before", n, events)
	}
	var told []string
	for _, n := range notificationsOf(t, a) {
		told = append(told, n.Title)
	}
	if want := []string{"notes failed", "notes recovered"}; !slices.Equal(told, want) {
		t.Errorf("one failed in the middle, and it told %q, want %q", told, want)
	}
}

func TestTheAppKnowsWhoFollowsUntilTheyLeave(t *testing.T) {
	a := testApp(t)
	follow := func() int { return len(a.graph.theApp().followers.Load().each()) }
	ctx, leave := context.WithCancel(t.Context())
	heard, left := make(chan struct{}, 2), make(chan struct{}, 2)
	for _, what := range []string{askWatch, askNotifications} {
		go func() {
			_ = a.graph.followables[what].follow(ctx, nil, func(any, error) error { heard <- struct{}{}; return nil })
			left <- struct{}{}
		}()
	}
	<-heard
	<-heard
	if n := follow(); n != 2 {
		t.Errorf("%d follow, not 2", n)
	}
	leave()
	<-left
	<-left
	if n := follow(); n != 0 {
		t.Errorf("%d still follow once they left", n)
	}
}

func TestAWatchHearsEachTickWhateverItShows(t *testing.T) {
	a := testApp(t)
	tick := ticksOn(t, pipelineOf(t, a))
	now := time.Now().Truncate(time.Second)
	tick(now)
	a.graph.sequencer.Going.Wait()
	for _, detail := range runstatus.Details {
		ctx, stop := context.WithCancel(t.Context())
		heard := make(chan *encodedStatus)
		go func() {
			_ = a.graph.followables[asksFor(detail)].follow(ctx, argsFor(StatusQuery{Detail: detail}), func(is any, _ error) error {
				select {
				case heard <- is.(*encodedStatus):
				case <-ctx.Done():
				}
				return nil
			})
		}()
		first := <-heard
		a.graph.sequencer.Going.Wait()
		now = now.Add(30 * time.Second)
		tick(now)
		select {
		case is := <-heard:
			if !bytes.Equal(is.Nodes, first.Nodes) {
				t.Errorf("%s: only time passed, and it shows %s, not still %s", detail, is.Nodes, first.Nodes)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: a tick wasn't heard, so whoever watches takes the daemon for gone", detail)
		}
		stop()
	}
}

func TestOnlyWhatChangesSomethingShownTakesAPlaceAmongTheLastChanges(t *testing.T) {
	a := testApp(t)
	tick := ticksOn(t, pipelineOf(t, a))
	year, month, day := time.Now().Date()
	now := time.Date(year, month, day, 12, 0, 0, 0, time.Local)
	remembered := func() (began []time.Time, quiet int) {
		a.graph.sequencer.Going.Wait()
		for _, c := range a.graph.evaluatorsFacts().Changes {
			if len(c.Reached) > 0 {
				began = append(began, c.Began)
			} else {
				quiet++
			}
		}
		return began, quiet
	}
	ticks := func() { now = now.Add(30 * time.Second); tick(now) }
	ticks()
	remembered()
	ticks()
	before, _ := remembered()
	if len(before) == 0 {
		t.Fatal("it remembers nothing of the start")
	}
	unused := a.graph.permission("camera")
	for name, changes := range map[string]func(){
		"a tick": ticks,
		"an unused permission": func() {
			now = now.Add(time.Second)
			worked(t, a.graph.writer.apply(&changeOf[*Permission]{unused, func(w state.Write, p *Permission) error {
				return p.state.Holds(w, permissionState{permissions.Status(now.String()), now})
			}}))
		},
	} {
		for range passing.Remembered + 1 {
			changes()
			remembered()
		}
		if after, quiet := remembered(); !reflect.DeepEqual(after, before) || quiet > 1 {
			t.Errorf("%s: of %d changes to what's shown it remembers %d, and %d that did nothing to it", name, len(before), len(after), quiet)
		}
	}
}

func TestTheLastChangeOfEachThingThatsFollowedIsRemembered(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "standup", "")
	g := a.graph
	pipelineOf(t, a)
	g.sequencer.Going.Wait()
	lastTo := func(word string) (is ChangeFacts) {
		facts := g.evaluatorsFacts()
		if len(facts.Changes) > passing.Remembered+len(facts.Ends) {
			t.Fatalf("it remembers %d changes", len(facts.Changes))
		}
		for _, c := range facts.Changes {
			if slices.Contains(c.Reached, word) {
				return c
			}
		}
		t.Fatalf("it remembers nothing of the last change to the %s", word)
		return is
	}
	worked(t, g.writer.apply(&changeOf[*appUpdate]{g.appUpdate(), func(w state.Write, n *appUpdate) error {
		return n.release.Holds(w, update.Reading{At: time.Now(), Latest: "v99.0.0"})
	}}))
	g.sequencer.Going.Wait()
	released := lastTo(EndUpdates)
	for i := range passing.Remembered + 1 {
		worked(t, g.writer.apply(&changeOf[*automation]{g.automation("standup"), func(w state.Write, n *automation) error {
			if i%2 == 0 {
				return n.paused.Holds(w, pause{})
			}
			n.paused.Store(w, nil)
			return nil
		}}))
		g.sequencer.Going.Wait()
	}
	if is := lastTo(EndUpdates); !is.Began.Equal(released.Began) {
		t.Errorf("after many others, the last change to the updates is %+v, not %+v", is, released)
	}
	if is := lastTo(EndStatus); !is.Began.After(released.Began) {
		t.Errorf("the last change to the status is still %+v", is)
	}
}

type hangs struct {
	leafOfTheApp
	tending
	begins state.Value[bool]
	until  chan struct{}
}

func (*hangs) Key() string  { return "hangs" }
func (*hangs) Name() string { return "hangs" }

func (n *hangs) tend(g *graph) {
	g.controller(n, does("settle").forAtMost(100*time.Millisecond), func(context.Context, *App, tryAgain) (ownChange[*hangs], error) {
		if n.begins.Load() != nil {
			<-n.until
		}
		return nil, nil
	}, changeTo(n))
	g.reporter(n, does("tell"), func(evaluating.Moved[*wholeStatus], []passing.Change) (does func()) {
		if n.begins.Load() == nil {
			return nil
		}
		return func() { <-n.until }
	}, outputOf(g.theApp().whole))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func TestChangesAtTheSameTimeAreRememberedApartAndNoneWaitsForWhatHangs(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"digest", "standup"} {
		writePrompt(t, a, name, "")
	}
	n := needed(a, &hangs{until: make(chan struct{})})
	g := a.graph
	pipelineOf(t, a)
	g.sequencer.Going.Wait()
	worked(t, g.writer.apply(&changeOf[*hangs]{n, func(w state.Write, n *hangs) error { return n.begins.Holds(w, true) }}))
	pauses := func(name string) {
		worked(t, g.writer.apply(&changeOf[*automation]{g.automation(name), func(w state.Write, n *automation) error { return n.paused.Holds(w, pause{}) }}))
	}
	changesNow := func() []ChangeFacts { return ok(g.evaluating.now())(t).Evaluators.Changes }
	ranFor := func(name string) (ran []string) {
		for _, c := range changesNow() {
			if slices.Equal(c.State, []string{automationKey + name + ": paused"}) {
				for _, r := range c.Ran {
					ran = append(ran, r.Evaluator)
				}
				return ran
			}
		}
		return nil
	}
	pauses("digest")
	pauses("standup")
	for name, other := range map[string]string{"digest": "standup", "standup": "digest"} {
		until(t, "remembered that "+name+" was paused", func() bool { return len(ranFor(name)) > 0 })
		ran := ranFor(name)
		if !slices.Contains(ran, automationKey+name+": status") || !slices.Contains(ran, "core: status") || slices.ContainsFunc(ran, func(e string) bool { return strings.HasPrefix(e, automationKey+other) }) {
			t.Errorf("while something hangs, pausing %s went through %q", name, ran)
		}
	}
	close(n.until)
	g.sequencer.Going.Wait()
}

func TestAChangeThatLeavesTheStatusAsItWasIsToldOnce(t *testing.T) {
	a := testApp(t)
	tick := ticksOn(t, pipelineOf(t, a))
	now := time.Now().Truncate(time.Second)
	tick(now)
	a.graph.sequencer.Going.Wait()
	heard := make(chan time.Time, 10)
	go func() {
		_ = a.graph.followables[askLastChange].follow(t.Context(), nil, func(began any, _ error) error {
			heard <- began.(lastChanged).Evaluated
			return nil
		})
	}()
	last := <-heard
	for range 2 {
		now = now.Add(30 * time.Second)
		tick(now)
		a.graph.sequencer.Going.Wait()
		select {
		case began := <-heard:
			if !began.After(last) {
				t.Fatalf("told of the change of %s after that of %s", began, last)
			}
			last = began
		case <-time.After(5 * time.Second):
			t.Fatal("a tick wasn't told of")
		}
	}
	a.graph.showsNext(askLastChange)
	select {
	case began := <-heard:
		t.Errorf("the change of %s was told of again", began)
	case <-time.After(2 * drawnEvery):
	}
}

func TestRememberingAChangeBeginsNoOther(t *testing.T) {
	a := testApp(t)
	pipelineOf(t, a)
	app := a.graph.theApp()
	remembered := state.PartOf(app.Key(), theLastChanges)
	for _, e := range a.graph.evaluated {
		if hears, _ := e.hook.itsList(); slices.Contains(hears, sequencer.Topic{From: stateChanges, What: remembered}) {
			t.Fatalf("%s hears of the last changes, and each time it runs is one more of them, without end", e.puts.Name())
		}
	}
	a.graph.sequencer.Going.Wait()
	is := []*passing.Change{{Began: time.Now()}}
	worked(t, a.graph.writer.apply(&changeOf[*appNode]{app, func(w state.Write, n *appNode) error { return n.lastChanges.Holds(w, n.lastChanges.Load().Now(is)) }}))
	a.graph.sequencer.Going.Wait()
	if now := app.lastChanges.Load().All(); !slices.Equal(is, now) {
		t.Errorf("remembering one change made it %d", len(now))
	}
}
