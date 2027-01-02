package engine

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func testApp(t testing.TB) *App {
	t.Helper()
	a := emptyApp(t)
	hasAProvider(t, a)
	return a
}

func emptyApp(t testing.TB) *App {
	t.Helper()
	a := withGraph(NewApp(LayoutOf(filepath.Join(t.TempDir(), "config.yaml")), secrets.NewMemory()))
	endsBeforeItsFolder(t, a.graph)
	return a
}

const testProvider = "test"

func hasAProvider(t testing.TB, a *App) {
	t.Helper()
	if err := errors.Join(providers.Write(a.Layout.Providers(), testProvider, map[string]string{"url": "http://localhost:1/v1", "model": "small"}),
		a.graph.settle(context.Background())); err != nil {
		t.Fatal(err)
	}
	providersRead(a.graph)
}

func endsBeforeItsFolder(t testing.TB, g *graph) {
	ctx, stop := context.WithCancel(context.Background())
	g.RunsUnder(ctx)
	t.Cleanup(func() {
		stop()
		ended := make(chan struct{})
		go func() { g.Close(); close(ended) }()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Error("the app under test still runs something 10s after its test")
		}
	})
}

func withGraph(a *App) *App {
	converted := a.convertsWhatWasLeft()
	g := a.hold(newGraph())
	g.startsFrom(context.Background(), converted)
	providersRead(g)
	g.afterEachChange(g.holdingAfter)
	for n := range all[statustree.Node](g) {
		g.holdingAfter([]string{n.Key()})
	}
	return a
}

func providerChecked(t testing.TB, a *App) {
	t.Helper()
	told(t, a)
	if n := usedProvider(a.graph); n != nil {
		if err := a.graph.run(t.Context(), n.checker); err != nil {
			t.Fatal(err)
		}
	}
	told(t, a)
}

func usedProvider(g *graph) *providerNode {
	return cmp.Or(g.provider(claudecode.Name), g.provider(testProvider))
}

func listingProviders(source string) string {
	if head, rest, is := strings.Cut(source, "---\n"); is && head == "" && !strings.Contains(rest, "llmProviders") && !strings.Contains(rest, ".backends") {
		return "---\nautonomator.llmProviders: [" + claudecode.Name + ", " + testProvider + "]\n" + rest
	}
	return source
}

func providersRead(g *graph) {
	for n := range g.providersSetUp() {
		_ = g.run(context.Background(), n.checker)
	}
}

func looksBack(n *runHistory) {
	if n.looker != nil && !n.g.hasBegun() {
		_ = n.g.run(context.Background(), n.looker)
	}
}

type inProcess struct{ daemon *daemon }

func (p inProcess) Dial() (io.ReadWriteCloser, error) {
	for n := range all[*runHistory](p.daemon.live) {
		looksBack(n)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer func() { _ = l.Close() }()
	here, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		return nil, err
	}
	there, err := l.Accept()
	if err != nil {
		return nil, err
	}
	s := &daemonSocket{daemon: p.daemon, ready: make(chan struct{})}
	s.started()
	go s.serve(context.Background(), there)
	return here, nil
}

func asked(a *App) *Client {
	return &Client{daemon: inProcess{&daemon{live: a.graph}}, running: func() bool { return true }}
}

func ownOf(a *App) *CommandsOwn { return &CommandsOwn{asked(a), a.Layout, a.Plugins.Secrets} }

func needed[T thing](a *App, n T) T {
	hasParts(a.graph, append(slices.Clone(bootGraph), part{n.Key(), func() thing { return n }}))
	return known(a.graph, n)
}

func hasParts(g *graph, parts []part) {
	_ = g.appliesAndSettles(context.Background(), &changeOf[*appNode]{g.theApp(), func(_ looper.Write, n *appNode) error {
		n.boot = parts
		g.Moved(n.Key())
		return nil
	}})
}

type wantsAnApp struct {
	leafOfTheApp
	tending
	app string
}

func (*wantsAnApp) Key() string             { return "wants an app" }
func (*wantsAnApp) Name() string            { return "wants an app" }
func (n *wantsAnApp) Tend()                 { g := n.g; g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing)) }
func (n *wantsAnApp) Implies() desired.Says { return desired.Says{Implies: []string{appKey + n.app}} }

func appWanted(a *App, name string) *ExternalApp {
	needed(a, &wantsAnApp{app: name})
	return a.graph.externalApp(name)
}

func (g *graph) afterEachChange(f func(moved []string)) {
	g.inside().EachWrite(func(pieces []string) (follows bool) {
		f(pieces)
		return true
	})
}

func (g *graph) listensToItsNewHooks(n thing) {
	_ = g.apply(&changeOf[thing]{n, func(w looper.Write, n thing) error {
		g.inside().HearsItsNewHooks(w, n)
		return nil
	}})
}

func actsOnItsGoal(g *graph, e *ExternalApp) error {
	_ = g.apply(&changeOf[*ExternalApp]{e, func(w looper.Write, e *ExternalApp) error {
		return e.goal.Holds(w, evaluating.Now(e.shouldBe(e.keptOpenByEach())))
	}})
	return ranOn(g, e.keeper)
}

type everythingChanged struct{}

func (*everythingChanged) apply(_ looper.Write, g *graph) error {
	for _, n := range g.All() {
		g.Moved(n.Key())
	}
	return nil
}

func (g *graph) withNothingFollowing(do func()) (moved []string) {
	noMore := g.inside().EachWrite(func(pieces []string) (follows bool) {
		moved = append(moved, pieces...)
		return false
	})
	do()
	noMore()
	return moved
}

func (g *graph) hasBegun() bool { return evaluating.Now(g.theApp().HasBegun()) }

func (g *graph) holdingAfter(changed []string) {
	if g.hasBegun() {
		return
	}
	kept := g.savedKeys()
	for _, key := range append(g.app.Layout.savedKeys(), changed...) {
		if gone := !kept[key] && slices.Contains(changed, g.theApp().Key()); gone || slices.Contains(changed, key) && g.thingAt(key) != nil {
			if is, err := g.saves(key); err == nil {
				_ = g.writeState(key, is)
			}
		}
		if name, ok := strings.CutPrefix(key, automationKey); ok && slices.Contains(changed, key) && g.automation(name) != nil {
			_ = g.inside().Does(g.automation(name).makesItsPing())
		}
	}
}

func restarted(a *App) {
	a.graph.Close()
	withGraph(a)
}

func sensedNow[T thing](a *App, of T, read looper.Reading[T]) error {
	change, err := read(context.Background(), looper.Fired{})
	if change == nil {
		return err
	}
	return errors.Join(err, a.graph.apply(&changeOf[T]{of, change}))
}

func decidedNow[T thing](a *App, of T, decide looper.Deciding[T]) error {
	return sensedNow(a, of, func(_ context.Context, by looper.Fired) (looper.Change[T], error) { return decide(by.Turn) })
}

func pipelineOf(t testing.TB, a *App) *pipeline {
	ctx, cancel := context.WithCancel(context.Background())
	p := newPipeline(ctx, a)
	t.Cleanup(func() {
		cancel()
		p.stop()
	})
	return begun(t, p)
}

func begun(t testing.TB, p *pipeline) *pipeline {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	g := p.a.graph
	_ = g.appliesAndSettles(ctx, &everythingChanged{})
	if err := g.begins(ctx)(ctx); ctx.Err() != nil {
		t.Fatalf("it never settled as it began: %v", err)
	}
	g.hasHeardAll()
	return p
}

func ranByHand(a *App, h *looper.Hook) error { return a.graph.run(context.Background(), h) }

func hooksThatRan(t testing.TB, g *graph) (sinceLast func() []string) {
	g.Going.Wait()
	var mu sync.Mutex
	var ran []string
	noMore := g.inside().BeforeEach(func(h *looper.Hook) {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, h.Name())
	})
	t.Cleanup(func() {
		g.Going.Wait()
		noMore()
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		is := ran
		ran = nil
		return is
	}
}

func ranOn(g *graph, h *looper.Hook, evs ...looper.Event) error {
	return g.inside().Fires(context.Background(), h, evs...)(context.Background())
}

func (n *automation) putsRunsOnRecord() {
	if h := hookNamed(n.g, "put on record what automation "+n.name+" runs"); h != nil {
		_ = n.g.inside().HearsFromNow(h)
	}
}

func askedToRun(a *App, name string) {
	a.graph.asks(context.Background(), newRunAsk(context.Background(), occurrence.At(name, occurrence.Manual, time.Now()), false, "", io.Discard))
}

func hookNamed(g *graph, name string) *looper.Hook {
	for h := range g.Hooks() {
		if h.Name() == name {
			return h
		}
	}
	return nil
}

func ranNamed(a *App, name string) error {
	h := hookNamed(a.graph, name)
	if h == nil {
		return errors.New("no hook is named " + name)
	}
	return ranByHand(a, h)
}

func ok[T any](v T, err error) func(testing.TB) T {
	return func(t testing.TB) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

type madeUp struct {
	of   *automation
	name string
	line string
	with *automationDefinition
	over chan struct{}
}

func (m *madeUp) Does(ctx context.Context, starts func() error) error {
	m.of.g.Going.Ends()
	defer m.of.g.Going.Begins()
	if err := starts(); err != nil {
		return err
	}
	select {
	case <-m.over:
	case <-ctx.Done():
	}
	return nil
}

func (m *madeUp) goesWith() *automationDefinition { return m.with }

func (m *madeUp) IsOver(error) {}

func (m *madeUp) ends() error {
	err := m.of.g.Write(context.Background(), func(w looper.Write) error {
		if m.line != "" {
			_ = m.of.history().drops(w, m.line)
		}
		m.of.g.queue.Says(w, m.name, itsRun{ended: true})
		return nil
	})
	close(m.over)
	for m.of.hasAJobNamed(m.name) {
		time.Sleep(time.Millisecond)
	}
	return err
}

func goes(n *automation, run runstatus.Run) (*madeUp, error) {
	m := &madeUp{of: n, over: make(chan struct{})}
	return m, n.g.Write(context.Background(), func(w looper.Write) error {
		line := n.history().named(history.Entry{Run: run})
		is := itsRun{occ: occurrence.At(n.name, occurrence.Manual, run.StartedAt), line: &line}
		if m.name = line.ID; run.Outcome == runstatus.OutcomeRunning {
			if _, err := n.history().files(w, line); err != nil {
				return err
			}
			_, m.line, _ = history.Split(line.ID)
			is.started, m.with = run.StartedAt, n.definition.Load()
		}
		n.g.queue.Queues(w, looper.Queued[itsRun]{Of: n.Key(), Name: m.name, Work: m, Is: is})
		return nil
	})
}

func recordRan(t testing.TB, a *App, name string, run runstatus.Run) {
	t.Helper()
	if err := ends(a, history.Entry{Run: run}, name); err != nil {
		t.Fatal(err)
	}
	hearsWhatRan(a, name)
}

func nowGoes(t testing.TB, a *App, name string, run runstatus.Run) *madeUp {
	t.Helper()
	m := ok(goes(a.graph.automation(name), run))(t)
	hearsWhatRan(a, name)
	return m
}

func ends(a *App, e history.Entry, name string) error {
	return a.graph.apply(itEnds(a, e, name))
}

func itEnds(a *App, e history.Entry, name string) Mutation {
	of := a.graph.automation(name)
	if _, alone := of.standsAlone(); e.IsDue() {
		e.StandsAlone = alone
	}
	return &changeOf[*runHistory]{of.history(), func(w looper.Write, n *runHistory) error {
		_, err := n.files(w, e)
		return err
	}}
}

func entryFor(occ occurrence.Actual, run runstatus.Run) history.Entry {
	return history.Entry{Run: forOccurrence(run, occ), Events: occ.Observed()}
}

func recordRun(a *App, occ occurrence.Actual, run runstatus.Run) {
	_ = ends(a, entryFor(occ, run), occ.Hook())
	hearsWhatRan(a, occ.Hook())
}

func recordMissed(a *App, why occurrence.Actual, run runstatus.Run) {
	n := a.graph.automation(why.Hook())
	if n.lessWhatItHas(why).Empty() {
		return
	}
	_ = a.graph.apply(&changeOf[*runHistory]{n.history(), func(w looper.Write, _ *runHistory) error { return n.turnsAway(w, notRun(why, run)) }})
	hearsWhatRan(a, why.Hook())
}

func (n *automation) waits() (each []occurrence.Actual) {
	for _, at := range n.timesMissed() {
		each = append(each, occurrence.At(n.name, occurrence.OnEvent, at))
	}
	for _, j := range n.jobs() {
		if r := runIn(j); r == nil || !r.isDue() || !j.HasntStarted() {
			continue
		} else if j.Is.occ.IsATime() {
			each = append(each, j.Is.occ)
		}
		for _, ev := range j.Is.occ.Observed() {
			each = append(each, occurrence.Of(n.name, occurrence.OnEvent, ev))
		}
	}
	return each
}

func isHeldUp(t *testing.T, n *automation, evs ...occurrence.Observed) {
	t.Helper()
	for _, ev := range evs {
		must(t, n.g.inside().Does(n.takesIn(occurrence.Of(n.name, occurrence.OnEvent, ev), false, nil)))
	}
	n.g.Going.Wait()
}

func (n *automation) waitsForNothing() bool { return len(n.waits()) == 0 }

func (g *graph) runsOrWillRun(automation string) bool {
	return g.inside().Busy(automation) || slices.ContainsFunc(g.automation(automation).jobs(), func(j itsJob) bool { return j.Held == "" })
}

func runsNow(p *pipeline, occ occurrence.Actual) {
	n := p.a.graph.automation(occ.Hook())
	sets(p.a.graph, func(w looper.Write) { n.queues(w, n.runFor(nil), occ, "") })
}

func (p *pipeline) reads(stream string, what streams.Read) {
	p.runner.Tells(looper.Event{Stream: stream, Says: what})
}

func cameOn(t *testing.T, a *App, stream string, ev occurrence.Observed) {
	t.Helper()
	_, of := a.graph.streamCalled(stream)
	sets(a.graph, func(w looper.Write) {
		must(t, of.logged.Change(w, func(l streams.Log) error {
			_, err := l.New([]occurrence.Observed{ev}, "", ev.At)
			return err
		}))
	})
}

func dueJob(a *App, why occurrence.Actual) looper.Job {
	n := a.graph.automation(why.Hook())
	n.putsRunsOnRecord()
	if why.IsATime() {
		n.isAsOf(a, why.At())
	}
	return n.takesIn(why, false, nil)
}

func (n *automation) isAsOf(a *App, now time.Time) {
	_ = a.writes(&changeOf[*automation]{n, func(w looper.Write, n *automation) error {
		if def, before := n.whileOn(), now.Add(-time.Second); def != nil && (n.onSince.Load() == nil || n.sinceWhenOn().After(before)) {
			n.onSince.Store(w, &occurrence.OnSince{ListensTo: def.listensTo(), Since: before})
		}
		is := n.g.clock().read()
		is.at = now
		if is.back.IsZero() {
			is.back = now.AddDate(0, 0, -1)
		}
		return n.g.clock().ticked.Holds(w, is)
	}})
}

func wasOnSince(t testing.TB, a *App, name string, at time.Time) {
	t.Helper()
	must(t, a.writes(&changeOf[*automation]{a.graph.automation(name), func(w looper.Write, n *automation) error {
		n.onSince.Store(w, &occurrence.OnSince{ListensTo: n.whileOn().listensTo(), Since: at})
		return nil
	}}))
}

func (n *automation) isOnSinceTheLastTick(t testing.TB, a *App) {
	t.Helper()
	wasOnSince(t, a, n.name, a.graph.clock().read().at)
}

func has(n *automation, outcome runstatus.Outcome) bool {
	return n.hasNow(func(r *history.Entry) bool { return r.Outcome == outcome })
}

func takesIn(a *App, name string, evs ...occurrence.Observed) {
	if a.graph.automation(name) == nil {
		return
	}
	for _, ev := range evs {
		_ = a.graph.inside().Does(a.graph.automation(name).runsForWhatItHears(looper.Fired{Events: eventsOn(ev.Stream, ev)}))
	}
}

func hearsWhatRan(a *App, name string) {
	n := a.graph.automation(name)
	if n == nil {
		return
	}
	its := n.history()
	_ = decidedNow(a, its, its.looksBackForGaps)
	_ = decidedNow(a, its, its.turnsAwayWhatWontRun)
	_ = decidedNow(a, n, n.settlesItsGaps)
}

func fails(a *App, stream, why string) error {
	return a.graph.apply(&streamReading{Name: stream, Read: streams.Read{At: time.Now(), Failed: said.T(why)}})
}

func failureOf(a *App, stream string) *streams.Failure {
	_, read := a.graph.streamCalled(stream)
	return read.state().Failing
}

func lastRunOf(a *App, name string) *runstatus.Run {
	if n := a.graph.automation(name); n != nil {
		return n.lastRun()
	}
	return nil
}

func waitOutcome(t *testing.T, a *App, name string, want runstatus.Outcome) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for _, r := range judgedStatus(t, a, time.Now()).Rows {
			if r.Name == name && r.LastRun != nil && r.LastRun.Outcome == want {
				return
			}
		}
	}
	t.Fatalf("%s never became %s", name, want)
}

func looksByTheClock(t testing.TB, g *graph) {
	t.Helper()
	runsNothing := &looper.Runner{}
	runsNothing.Stop()
	if err := g.runStreams(context.Background(), runsNothing); err != nil {
		t.Fatal(err)
	}
}

func (a *App) writes(m Mutation) error { return a.graph.appliesAndSettles(context.Background(), m) }

func sets(g *graph, its func(w looper.Write)) {
	_ = g.Write(context.Background(), func(w looper.Write) error { its(w); return nil })
}

func ticksOn(t testing.TB, p *pipeline) func(now time.Time) {
	var since time.Time
	return func(now time.Time) {
		t.Helper()
		g := loaded(p.a)
		if since.IsZero() {
			sets(g, func(w looper.Write) { g.clock().ticked.Store(w, &timeRead{at: now}) })
			for n := range all[*automation](g) {
				must(t, decidedNow(p.a, n, n.followsTheClockBack))
			}
			if !evaluating.Now(g.theApp().RunsStreams()) {
				looksByTheClock(t, g)
			}
		}
		tick := occurrence.Tick{Since: since, At: now}
		since = now
		tells(p, clockTicks, tick)
		for _, each := range whatItsTimeFor([]time.Duration{occurrence.TickEvery, time.Minute, 5 * time.Minute, time.Hour}, tick.Since, now) {
			tells(p, looper.ItsTime, each)
		}
	}
}

func ticksOf(t *testing.T, a *App) func(time.Time) {
	p := pipelineOf(t, a)
	tick := ticksOn(t, p)
	return func(now time.Time) {
		t.Helper()
		tick(now)
		p.a.graph.Going.Wait()
	}
}

func tells[E any](p *pipeline, stream looper.Stream[E], each ...E) {
	p.a.graph.writes(string(stream), toldByTheApp(stream.Saying(each...)))
}

func synced(t testing.TB, p *pipeline) {
	t.Helper()
	loaded(p.a)
	if err := p.a.graph.runStreams(context.Background(), p.runner); err != nil {
		t.Fatal(err)
	}
}

func judgedStatus(t testing.TB, a *App, now time.Time) *runstatus.Snapshot {
	t.Helper()
	return judgedOn(t, a, a.graph, now)
}

func judgedOn(t testing.TB, a *App, g *graph, now time.Time) *runstatus.Snapshot {
	t.Helper()
	if g.app == nil {
		NewApp(a.Layout, a.Plugins.Secrets).hold(g)
	}
	_ = g.settle(context.Background())
	return g.shownAt(t, now)
}

func (g *graph) shownAt(t testing.TB, now time.Time) *runstatus.Snapshot {
	t.Helper()
	if clock := g.clock(); clock != nil {
		if err := g.apply(&changeOf[*clockStream]{clock, func(w looper.Write, n *clockStream) error {
			return n.ticked.Holds(w, timeRead{at: now, back: n.read().back})
		}}); err != nil {
			t.Fatal(err)
		}
	}
	is := ok(g.statusNow())(t).whole.all.Snapshot(false)
	is.UpdatedAt = now
	return is
}

func (g *graph) eachStatus(saw func(*wholeStatus)) {
	n := g.theApp()
	looper.Evaluator(n, "what the test sees", evaluating.Of1(n.whole, func(is *wholeStatus) bool { saw(is); return true }))
	_ = g.appliesAndSettles(context.Background(), &changeOf[*appNode]{n, func(w looper.Write, n *appNode) error {
		g.inside().HearsItsNewHooks(w, n)
		return nil
	}})
}

func statusOf(t testing.TB, a *App, now time.Time) map[string]runstatus.Entry {
	t.Helper()
	s := judgedStatus(t, a, now)
	out := map[string]runstatus.Entry{}
	for _, r := range s.Rows {
		out[r.Name] = r
	}
	return out
}

func statusProblems(t testing.TB, a *App) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range judgedStatus(t, a, time.Now()).Rows {
		var own []string
		for _, p := range r.Problems {
			if p.Health == runstatus.HealthError {
				own = append(own, p.Text+" "+p.Fix)
			}
		}
		if len(own) > 0 {
			out[r.Name] = strings.Join(own, "; ")
		}
	}
	return out
}

func writePrompt(t testing.TB, a *App, name, front string) *automationDefinition {
	t.Helper()
	x := writeUntrusted(t, a, name, front)
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
	return x
}

func writeUntrusted(t testing.TB, a *App, name, front string) *automationDefinition {
	t.Helper()
	src := listingProviders("---\n" + front + "---\nGo.")
	if err := addedOn(a, name, func() error {
		writeFile(t, promptPath(a.Layout, name, src), src)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	x, err := a.InstalledAutomation(name)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func writeFile(t testing.TB, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	return string(ok(os.ReadFile(path))(t))
}

func addedOn(a *App, name string, write func() error) error {
	added := !a.graph.has(automationKey + name)
	if err := write(); err != nil {
		return err
	}
	_ = a.graph.settle(context.Background())
	if !added {
		return nil
	}
	_, err := asked(a).SetEnabled(Hooks, name, true)
	return err
}

func storeAdd(a *App, name, path string) (automations.Definition, error) {
	dir := a.Layout.Automations()
	if err := addedOn(a, name, func() error {
		return written(dir, name, path, automations.Parse, automations.Stage, automations.Write)
	}); err != nil {
		return automations.Definition{}, err
	}
	return automations.ReadIn(dir, name)
}

func writeStream(a *App, name, path string) error {
	return written(a.Layout.Streams(), name, path, streams.Parse, streams.Stage, streams.Write)
}

func written[D any](dir, name, path string, parse func(name, path, source string) (D, error), stage func(dir string, d D) (string, error), write func(dir string, d D, staged string) error) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	d, err := parse(name, path, string(raw))
	if err != nil {
		return err
	}
	staged, err := stage(dir, d)
	if err != nil {
		return err
	}
	return write(dir, d, staged)
}

func promptPath(l Layout, name, _ string) string {
	return automations.PromptPath(l.Automations(), name)
}

func reloaded(t *testing.T, a *App) *App {
	t.Helper()
	cur := NewApp(a.Layout, secrets.NewMemory())
	return withGraph(cur)
}

func loaded(a *App) *graph {
	_ = a.graph.settle(context.Background())
	return a.graph
}

func told(t testing.TB, a *App) {
	t.Helper()
	if err := a.graph.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func setEnabled(t testing.TB, a *App, hook string, on bool) time.Time {
	t.Helper()
	if _, err := asked(a).SetEnabled(Hooks, hook, on); err != nil {
		t.Fatal(err)
	}
	return time.Now()
}

func problemSaying(ps []runstatus.Reason, text string) *runstatus.Reason {
	for i := range ps {
		if strings.Contains(ps[i].Text, text) {
			return &ps[i]
		}
	}
	return nil
}

func (a *App) reloaded(t *testing.T) *App {
	t.Helper()
	b := withGraph(NewApp(a.Layout, a.Plugins.Secrets))
	endsBeforeItsFolder(t, b.graph)
	return b
}

func published(s *runstatus.Status, key string) runstatus.Node {
	if i := slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == key }); i >= 0 {
		return s.Nodes[i]
	}
	return runstatus.Node{}
}

func waiting(s *runstatus.Snapshot) int {
	n := 0
	for _, r := range s.Reaching() {
		if strings.Contains(r.Text, "to acknowledge") {
			n++
		}
	}
	return n
}

func addPlugin(t *testing.T, a *App, name, source string) *Plugin {
	t.Helper()
	writeFile(t, Plugins.file(a.Layout, name), source)
	told(t, a)
	if err := ownOf(a).trustOne(Plugins, name); err != nil {
		t.Fatal(err)
	}
	return a.graph.pluginNamed(name)
}

func (p *pipeline) prints(stream string, evs []occurrence.Observed) {
	p.reads(stream, streams.Read{At: time.Now(), Events: from(stream, evs)})
	var automators []*looper.Hook
	for n := range all[*automation](p.a.graph) {
		automators = append(automators, n.automator)
	}
	_ = p.a.graph.OnceDone(context.Background(), automators...)
}

func from(stream string, evs []occurrence.Observed) []occurrence.Observed {
	evs = slices.Clone(evs)
	for i := range evs {
		evs[i].Stream = stream
	}
	return evs
}

func addProvider(t *testing.T, a *App, name string, fields map[string]string) {
	t.Helper()
	if _, err := asked(a).AddProvider(name, fields, false); err != nil {
		t.Fatal(err)
	}
}

func trusts(t *testing.T, a *App, s Store, name string) {
	t.Helper()
	r := ok(asked(a).ReviewTrust(s, name))(t)
	if _, err := asked(a).ApplyTrust(s, name, r, OnlyTrust); err != nil {
		t.Fatal(err)
	}
}

func dryRuns(ctx context.Context, n *automation) error {
	return n.runsByHand(ctx, true)
}

func (n *automation) runsByHand(ctx context.Context, dryRun bool) error {
	n.putsRunsOnRecord()
	ask := newRunAsk(ctx, occurrence.At(n.name, occurrence.Manual, time.Now()), dryRun, "", io.Discard)
	n.g.asks(ctx, ask)
	_, err := ask.wait(ctx)
	return err
}

func timesOf(t *testing.T, a *App, name string) []string {
	t.Helper()
	runs, err := history.List(a.Layout.History(), history.Filter{Hook: name})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range slices.Backward(runs) {
		out = append(out, r.For.Local().Format("15:04 ")+string(r.Outcome))
	}
	return out
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func endsStream(p *pipeline, stream string) {
	as, _ := p.runner.Running(stream)
	p.runner.End(stream, as)
}
