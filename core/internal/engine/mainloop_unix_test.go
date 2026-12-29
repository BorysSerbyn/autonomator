//go:build unix

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func toldOf(key string) Notification {
	return Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: key + " failed"}, About: key, Red: true}}
}

func keysOf(g *graph) (keys []string) {
	for _, n := range g.exists.All() {
		keys = append(keys, n.Key())
	}
	return keys
}

func slowed(t *testing.T, a *App, by time.Duration, hooks ...string) *pipeline {
	t.Helper()
	p := newPipeline(t.Context(), a)
	t.Cleanup(p.stop)
	p.disp.Hook = func(name string) *dispatch.Hook {
		if p.disp.Busy(name) && slices.ContainsFunc(hooks, func(slow string) bool { return strings.HasPrefix(name, slow) }) {
			time.Sleep(by)
		}
		return a.graph.named(name)
	}
	return begun(t, p)
}

func TestTheAppBuildsTheRestFromItselfAlone(t *testing.T) {
	was := testApp(t)
	addPlugin(t, was, "mail", "command: \"false\"\n")
	trustedProgram(t, was, "backup", "needs: [bridge]\n", "true\n")

	a := NewApp(was.Layout, was.Plugins.Secrets)
	g, asked, held := newGraph(), make(chan struct{}), make(chan struct{})
	once := sync.OnceFunc(func() { close(asked) })
	var ran sync.Map
	g.disp.Hook = func(name string) *dispatch.Hook {
		if g.disp.Busy(name) {
			ran.Store(name, true)
		}
		if name == "make "+whatShouldExist {
			once()
			<-held
		}
		return g.named(name)
	}
	built := make(chan struct{})
	go func() { a.hold(g); close(built) }()
	<-asked
	if keys := keysOf(g); !slices.Equal(keys, []string{"core"}) {
		t.Fatalf("it begins with %q", keys)
	}
	close(held)
	<-built
	if err := g.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"data folder", "config", "automation:backup", "app:bridge", "plugin:mail", "sign-in:mail"} {
		if !g.has(key) {
			t.Errorf("%s isn't there: %q", key, keysOf(g))
		}
	}
	g.disp.Wait()
	for h := range g.hooks {
		if _, did := ran.Load(h.Name()); did && !h.builds() && h != Hook(g.dataFolder().looker) && len(h.listensTo()) == 0 {
			t.Errorf("%s ran before the app began", h.Name())
		}
	}
}

func TestWhatCantBeReadAsTheDaemonStartsIsntGone(t *testing.T) {
	a := testApp(t)
	backup := trustedProgram(t, a, "backup", "", "true\n")
	a.graph.savedAtStop()
	if err := a.graph.writer.apply(toldOf("automation:standup")); err != nil {
		t.Fatal(err)
	}
	a.graph.savedAtStop()
	readable := unreadable(t, a, Hooks)
	b := a.reloaded(t)
	pipelineOf(t, b)
	if _, err := asked(b).SetEnabled(Hooks, "backup", true); err == nil {
		t.Error("what isn't read yet is resumed")
	}
	if told := toldRed(b.graph); !slices.Contains(told, "automation:standup") || !exists(b.Layout.StateOf("automation:backup")) {
		t.Fatalf("what can't be read is taken for gone: told of %q", told)
	}
	readable()
	if err := b.graph.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rd := b.Assess(backup); !rd.runs() || slices.Contains(toldRed(b.graph), "automation:standup") {
		t.Fatalf("once it can be read: %+v, told of %q", rd.untrusted, toldRed(b.graph))
	}
}

func TestACommandReturnsOnceWhatFollowsFromItIsDone(t *testing.T) {
	a := testApp(t)
	p := photosApp(t, a)
	trustedProgram(t, a, "album", "needs: [photos]\n", "true\n")
	setEnabled(t, a, "album", true)
	slowed(t, a, 60*time.Millisecond, "keep "+whatShouldExist, "make "+whatShouldExist, "forget what was last told", "delete the state files", "keep photos open")
	g := a.graph
	from := filepath.Join(t.TempDir(), "routine.yaml")
	writeExe(t, filepath.Dir(from), "prog", "true\n")
	writeFile(t, from, "executable: ./prog\nwrites: false\nneeds: [ghost]\n")
	for _, enabled := range []bool{false, true} {
		if _, err := ownOf(a).Add(t.Context(), Hooks, "backup", from, false); err != nil {
			t.Fatal(err)
		}
		if n := g.automation("backup"); n == nil || len(edgesOf(n)) != 1 || !g.has("app:ghost") {
			t.Fatalf("added, without what it needs: %q", keysOf(g))
		}
		if err := g.writer.applyAndAwait(t.Context(), toldOf("app:ghost")); err != nil {
			t.Fatal(err)
		}
		if enabled {
			setEnabled(t, a, "backup", true)
			if err := g.saveState("automation:backup"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := asked(a).Delete(Hooks, "backup"); err != nil {
			t.Fatal(err)
		}
		if g.has("automation:backup") || g.has("app:ghost") || len(toldRed(g)) > 0 || exists(a.Layout.StateOf("automation:backup")) {
			t.Fatalf("deleted (enabled: %v), with what followed from it there: %q, told of %q", enabled, keysOf(g), toldRed(g))
		}
	}
	addApp(t, a, "music", "true\n", "true\n", false)
	if err := g.writer.applyAndAwait(t.Context(), toldOf("app:music")); err != nil {
		t.Fatal(err)
	}
	if _, err := asked(a).Delete(Apps, "music"); err != nil || len(toldRed(g)) > 0 {
		t.Fatalf("deleted, and still told of it: %q, %v", toldRed(g), err)
	}
	setEnabled(t, a, "album", false)
	if err := errors.Join(os.Remove(p.marker), ranByHand(a, g.externalApp("photos").checker)); err != nil || starts(p.starts) != 0 {
		t.Fatalf("closed while nothing on needs it: %v, %d starts", err, starts(p.starts))
	}
	touch(t, p.marker)
	if err := ranByHand(a, g.externalApp("photos").checker); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.marker); err != nil {
		t.Fatal(err)
	}
	if setEnabled(t, a, "album", true); starts(p.starts) != 1 {
		t.Fatal("resumed, and the app it needs wasn't opened by then")
	}
	changeSetting(t, a, "apps.keep-open", "false")
	if err := errors.Join(os.Remove(p.marker), ranByHand(a, g.externalApp("photos").checker)); err != nil || starts(p.starts) != 1 {
		t.Fatalf("opened with apps.keep-open off: %v, %d starts", err, starts(p.starts))
	}
	if changeSetting(t, a, "apps.keep-open", "true"); starts(p.starts) != 2 {
		t.Fatal("apps are kept open again, and the one that's needed wasn't opened by then")
	}
}

type becomesThe struct {
	of   *automation
	def  automationDefinition
	with trust.Record
}

func (c *becomesThe) apply(*graph) error {
	return errors.Join(c.of.definition.holds(c.def), c.of.trusted.holds(c.with))
}

func TestWhatComesWhileTheGraphIsBehindWaitsForItAndRuns(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	desc := "executable: ./act\nwrites: false\non: {stream: cal}\n"
	addOnEvents(t, a, "open-meet", "routine.yaml", desc+"needs: [bridge]\n", "cat >> got.jsonl\n")
	addApp(t, a, "bridge", "true\n", "true\n", true)
	n, path := a.graph.automation("open-meet"), Hooks.file(a.Layout, "open-meet")
	needsIt := becomesThe{n, *n.runnable(), *n.trusted.Load()}
	writeFile(t, path, desc)
	told(t, a)
	x := ok(a.InstalledAutomation("open-meet"))(t)
	if err := a.change(&trusted{Approvals: map[string]trust.Approval{n.Key(): x.Approval}, At: time.Now()}); err != nil || !n.assess().runs() {
		t.Fatalf("it doesn't run without the app: %v", err)
	}
	p := slowed(t, a, 300*time.Millisecond, "keep "+whatShouldExist, "make "+whatShouldExist)
	without := becomesThe{n, *n.runnable(), *n.trusted.Load()}
	isBehind := func() {
		t.Helper()
		if err := errors.Join(a.change(&without), a.graph.writer.apply(&needsIt)); err != nil || a.graph.needsTakenIn(n) == nil {
			t.Fatalf("the graph isn't behind, so this tests nothing: %v", err)
		}
	}
	isBehind()
	if err := ownOf(a).TrustAs(map[string]trust.Approval{n.Key(): needsIt.with.Approval}); err != nil {
		t.Fatalf("trusted while the graph is behind: %v", err)
	}
	isBehind()
	submit(p, "open-meet", event("1", "meeting.started", time.Now()))
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"1"}) {
		runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "open-meet"})
		t.Fatalf("ran for %q: %+v", got, runs)
	}
}

func TestATickThatComesWhileAPlaceIsKeptIsKeptToo(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "schedule: \"0 9 * * *\"\n", "true\n")
	setEnabled(t, a, "backup", true)
	n, p := a.graph.automation("backup"), pipelineOf(t, a)
	p.disp.Wait()
	runs, held := make(chan struct{}), make(chan struct{})
	var holds atomic.Bool
	p.disp.Hook = func(name string) *dispatch.Hook {
		if strings.HasPrefix(name, "take in what") && p.disp.Busy(name) && !holds.Swap(true) {
			close(runs)
			<-held
		}
		return a.graph.named(name)
	}
	for _, h := range n.toDo().itsHooks() {
		if strings.HasPrefix(h.Name(), "take in what") {
			p.disp.Take(byHandNow(h)...)
		}
	}
	<-runs
	now := time.Now()
	p.disp.Take(given(a.graph.subscribedTo(theClock).hearing(anyPart), occurrence.Observed{ID: "tick", Type: occurrence.Ticked, At: now, Stream: theClock, Data: occurrence.Tick{At: now}.Data()})...)
	close(held)
	p.disp.Wait()
	if n.toDo().isAt().Listening == nil {
		t.Fatal("the tick that came while it ran was dropped")
	}
}

func TestAnAppThatWontOpenIsTriedOnceByWhatBeginsToNeedIt(t *testing.T) {
	a := testApp(t)
	shortAppWait(t)
	log := filepath.Join(t.TempDir(), "tried")
	addApp(t, a, "stuck", "exit 1\n", "echo >> '"+log+"'\n", true)
	trustedProgram(t, a, "backup", "needs: [stuck]\n", "true\n")
	setEnabled(t, a, "backup", false)
	pipelineOf(t, a)
	if setEnabled(t, a, "backup", true); starts(log) != 1 {
		t.Fatalf("tried %d times", starts(log))
	}
}

func TestNothingBeginsOnAThingThatsToGo(t *testing.T) {
	a := testApp(t)
	photosApp(t, a)
	x := trustedProgram(t, a, "backup", "", "true\n")
	setEnabled(t, a, "backup", true)
	p, g := pipelineOf(t, a), a.graph
	p.disp.Wait()
	n, e := g.automation("backup"), g.externalApp("photos")
	forgotten := func(o needsTrust) error {
		return errors.Join(o.restore(nil, o.Key()), o.installed().fileGone.holds(time.Now()))
	}
	held := make(chan struct{})
	letsGo := sync.OnceFunc(func() { close(held) })
	defer letsGo()
	var holds atomic.Bool
	p.disp.Hook = func(name string) *dispatch.Hook {
		if name == "make "+whatShouldExist && p.disp.Busy(name) && !holds.Swap(true) {
			<-held
		}
		return g.named(name)
	}
	for _, path := range []string{Hooks.file(a.Layout, "backup"), Apps.file(a.Layout, "photos")} {
		if err := os.RemoveAll(filepath.Dir(path)); err != nil {
			t.Fatal(err)
		}
	}
	p.disp.Take(byHandNow(g.dataFolder().looker)...)
	eventually(t, "their files weren't taken in as gone", func() bool { return !hasFile(n) && !hasFile(e) })
	if err := errors.Join(g.writer.apply(&changeOf[needsTrust]{n, forgotten}), g.writer.apply(&changeOf[needsTrust]{e, forgotten})); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it wasn't decided that they go", func() bool { return !g.theApp().shouldExist(n) && !g.theApp().shouldExist(e) })
	if g.exists.At(n.Key()) == nil || g.exists.At(e.Key()) == nil {
		t.Fatal("they're gone already, so this tests nothing")
	}
	runs := g.writer.apply(&ranRun{Name: "backup", Entry: history.Entry{Run: runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning}}, with: x})
	claims := g.writer.apply(&appsClaimed{by: n, hold: []*ExternalApp{e}})
	letsGo()
	if err := g.disp.OnceBuilt(t.Context()); err != nil {
		t.Fatal(err)
	}
	if runs == nil || claims == nil || g.has(n.Key()) || g.has(e.Key()) || len(n.going()) > 0 || e.claimed() {
		t.Fatalf("begun on what was to go: %v, %v, and there's %q", runs, claims, keysOf(g))
	}
}

func pointersIn(g *graph) (to []statustree.Node) {
	kept := []*subscribedTo{&g.theApp().told}
	for _, n := range all[thing](g) {
		for _, l := range n.tendedBy().goesTo() {
			to = append(to, l.to)
		}
		for _, s := range n.tendedBy().streams {
			kept = append(kept, &s.subscribedTo)
		}
		switch n := n.(type) {
		case *Stream:
			kept = append(kept, &n.subscribedTo)
		case *appStream:
			kept = append(kept, &n.told)
		}
	}
	for _, s := range kept {
		to = append(to, s.listeners()...)
	}
	return to
}

func TestWhatGoesOrIsReplacedIsPointedAtNoMore(t *testing.T) {
	a := testApp(t)
	photosApp(t, a)
	pipelineOf(t, a)
	g := a.graph
	pointsOnlyAtWhatExists := func(after string) {
		t.Helper()
		if err := g.settle(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, n := range pointersIn(g) {
			if g.exists.At(n.Key()) != n {
				t.Errorf("%s, and a %s that's gone is still pointed at", after, n.Key())
			}
		}
	}
	add := func() *automation {
		t.Helper()
		trustedProgram(t, a, "album", "needs: [photos]\non: {stream: app-events, type: status}\n", "true\n")
		setEnabled(t, a, "album", true)
		return g.automation("album")
	}
	was := add()
	if _, err := asked(a).Delete(Hooks, "album"); err != nil {
		t.Fatal(err)
	}
	pointsOnlyAtWhatExists("deleted")
	if add() == was {
		t.Fatal("added again, and it's the one that went")
	}
	pointsOnlyAtWhatExists("added again")
	builtIn := g.exists.At("stream:app-events")
	addStream(t, a, "app-events", "executable: ./watch\nmode: live\n", "sleep 60\n")
	pointsOnlyAtWhatExists("a built-in stream replaced by a file's")
	if s := lineTo[*Stream](g.automation("album")); s == nil || g.exists.At("stream:app-events") == builtIn {
		t.Fatal("the automation doesn't hear the stream that took the name over")
	}
}
