//go:build unix

package engine

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type photos struct {
	marker, starts, stops, broken string
}

func photosApp(t *testing.T, a *App) photos {
	t.Helper()
	tmp := t.TempDir()
	p := photos{marker: filepath.Join(tmp, "running"), starts: filepath.Join(tmp, "starts"), stops: filepath.Join(tmp, "stops"),
		broken: filepath.Join(tmp, "broken")}
	src := t.TempDir()
	writeExe(t, src, "start", "echo >> '"+p.starts+"'; [ ! -e '"+p.broken+"' ] || { echo 'no disk' >&2; exit 1; }; touch '"+p.marker+"'\n")
	writeExe(t, src, "stop", "echo >> '"+p.stops+"'; rm -f '"+p.marker+"'\n")
	desc := filepath.Join(src, apps.File)
	writeExe(t, src, "running", "[ -e '"+p.marker+"' ]\n")
	if err := os.WriteFile(desc, []byte("running: ./running\nstart: ./start\nstop: ./stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ownOf(a).Add(context.Background(), Apps, "photos", desc, false); err != nil {
		t.Fatal(err)
	}
	a.LoadInstallations()
	x, err := a.find(Apps, "photos")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
	p.open(t)
	return p
}

func (p photos) open(t *testing.T) {
	t.Helper()
	touch(t, p.marker)
}

func trustedProgram(t *testing.T, a *App, name, desc, body string) *automationDefinition {
	t.Helper()
	src := t.TempDir()
	writeExe(t, src, "prog", body)
	path := filepath.Join(src, "routine.yaml")
	if err := os.WriteFile(path, []byte("executable: ./prog\nwrites: false\n"+desc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeAdd(a, name, path); err != nil {
		t.Fatal(err)
	}
	x, err := a.InstalledAutomation(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
	return x
}

func holder(t *testing.T, a *App, name string) (x *automationDefinition, release func()) {
	t.Helper()
	gate := filepath.Join(t.TempDir(), "go")
	x = trustedProgram(t, a, name, "holds: [photos]\n", untilExists(gate))
	return x, func() {
		if err := os.WriteFile(gate, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func byDaemon(a *App, name string, dryRun bool) chan error {
	done := make(chan error, 1)
	go func() {
		_, err := NewClient(a.Layout).RunByDaemon(context.Background(), RunAsked{Name: name, DryRun: dryRun}, io.Discard)
		done <- err
	}()
	return done
}

func changeSetting(t *testing.T, a *App, key, value string) {
	t.Helper()
	if _, err := asked(a).SetSetting(key, value); err != nil {
		t.Fatal(err)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

func finished(t *testing.T, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the run didn't finish")
	}
}

func TestAHoldKeepsAnAppClosedForItsRun(t *testing.T) {
	a := testApp(t)
	p := photosApp(t, a)
	_, release := holder(t, a, "backup")
	trustedProgram(t, a, "viewer", "needs: [photos]\n", "true\n")
	startDaemon(t, a, "backup")
	held := byDaemon(a, "backup", false)
	eventually(t, "backup never held photos closed", func() bool { return starts(p.stops) == 1 && !appRunning(a, "photos") })

	needing := byDaemon(a, "viewer", false)
	eventually(t, "viewer isn't waiting for photos", func() bool {
		r := lastRunOf(a, "viewer")
		return r != nil && r.Outcome == runstatus.OutcomeQueued && r.Reason == "waiting for photos: backup holds it closed"
	})
	setEnabled(t, a, "viewer", true)
	if err := NewClient(a.Layout).OpenExternalApp(context.Background(), "nowhere"); err == nil || err.Error() != "the app nowhere isn't installed" {
		t.Fatalf("opening an app that isn't installed: %v", err)
	}
	if err := NewClient(a.Layout).OpenExternalApp(context.Background(), "photos"); err == nil || !strings.Contains(err.Error(), "held closed by backup") {
		t.Fatalf("opened while held: %v", err)
	}
	if starts(p.starts) != 0 {
		t.Fatal("photos was opened while held, or while kept open")
	}

	release()
	finished(t, held)
	finished(t, needing)
	if starts(p.starts) != 1 || !appRunning(a, "photos") {
		t.Fatalf("photos wasn't reopened once: %d starts", starts(p.starts))
	}

	changeSetting(t, a, "apps.keep-open", "false")
	looks := func() { worked(t, ranByHand(a, a.graph.externalApp("photos").checker)) }
	looks()
	if err := os.Remove(p.marker); err != nil {
		t.Fatal(err)
	}
	looks()
	finished(t, byDaemon(a, "backup", false))
	if starts(p.starts) != 1 || starts(p.stops) != 1 {
		t.Fatalf("a hold of a closed app opened or quit it: %d starts, %d stops", starts(p.starts), starts(p.stops))
	}
	p.open(t)
	if err := <-byDaemon(a, "backup", true); err != nil || starts(p.stops) != 1 {
		t.Fatalf("a dry run held photos: %v, %d stops", err, starts(p.stops))
	}
}

func TestAHoldWaitsForRunsThatNeedTheApp(t *testing.T) {
	a := testApp(t)
	p := photosApp(t, a)
	gate := filepath.Join(t.TempDir(), "go")
	trustedProgram(t, a, "viewer", "needs: [photos]\n", untilExists(gate))
	_, release := holder(t, a, "backup")
	release()
	startDaemon(t, a, "backup")
	needing := byDaemon(a, "viewer", false)
	eventually(t, "viewer never started", func() bool { r := lastRunOf(a, "viewer"); return r != nil && r.Outcome == runstatus.OutcomeRunning })
	holding := byDaemon(a, "backup", false)
	eventually(t, "backup isn't waiting for viewer", func() bool {
		r := lastRunOf(a, "backup")
		return r != nil && r.Outcome == runstatus.OutcomeQueued && r.Reason == "waiting for photos: a run that needs it running is using it"
	})
	if starts(p.stops) != 0 {
		t.Fatal("photos was quit under a run that needs it")
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	finished(t, needing)
	finished(t, holding)
	if starts(p.stops) != 1 || starts(p.starts) != 1 {
		t.Fatalf("quit %d times, reopened %d times", starts(p.stops), starts(p.starts))
	}
}

func TestOverlappingHoldsReopenOnceTheLastIsDone(t *testing.T) {
	a := testApp(t)
	p := photosApp(t, a)
	_, releaseBackup := holder(t, a, "backup")
	_, releaseSync := holder(t, a, "sync")
	startDaemon(t, a, "backup")
	first := byDaemon(a, "backup", false)
	eventually(t, "backup never held photos", func() bool { return len(a.graph.externalApp("photos").holders()) == 1 })
	second := byDaemon(a, "sync", false)
	eventually(t, "the holds didn't overlap", func() bool { return slices.Equal(a.graph.externalApp("photos").holders(), []string{"backup", "sync"}) })

	releaseBackup()
	finished(t, first)
	if starts(p.starts) != 0 || appRunning(a, "photos") {
		t.Fatal("photos was reopened while sync still held it")
	}
	releaseSync()
	finished(t, second)
	if starts(p.stops) != 1 || starts(p.starts) != 1 {
		t.Fatalf("quit %d times, reopened %d times", starts(p.stops), starts(p.starts))
	}
}

func TestAClosedAppIsReopenedOnceNoHoldRemains(t *testing.T) {
	a := testApp(t)
	p := photosApp(t, a)
	keepAppOpen(a, "photos")
	held := &appsClaimed{by: newAutomation("live"), hold: []*ExternalApp{a.graph.externalApp("photos")}}
	if err := a.graph.writer.apply(held); err != nil {
		t.Fatal(err)
	}
	keepAppOpen(a, "photos")
	if starts(p.stops) != 1 || starts(p.starts) != 0 {
		t.Fatalf("not quit once for the hold: %d stops, %d starts", starts(p.stops), starts(p.starts))
	}
	if err := a.graph.writer.apply(appsReleased{held}); err != nil {
		t.Fatal(err)
	}
	keepAppOpen(a, "photos")
	if starts(p.starts) != 1 || a.graph.externalApp("photos").closed.Load() != nil {
		t.Fatalf("not reopened once the last hold was gone: %d starts", starts(p.starts))
	}
}

func TestWhatAHoldIsTrustedWith(t *testing.T) {
	a := testApp(t)
	photosApp(t, a)
	src := t.TempDir()
	writeExe(t, src, "prog", "true\n")
	desc := filepath.Join(src, "routine.yaml")
	add := func(file string) error {
		t.Helper()
		if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\n"+file), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := ownOf(a).Add(context.Background(), Hooks, "backup", desc, false)
		return err
	}
	if err := add("needs: [photos]\nholds: [photos]\n"); err == nil || !strings.Contains(err.Error(), "both needs and holds photos") {
		t.Fatalf("added a program that needs and holds one app: %v", err)
	}
	if err := add("holds: [photos, albums]\n"); err != nil {
		t.Fatal(err)
	}
	x, err := a.InstalledAutomation("backup")
	if err != nil {
		t.Fatal(err)
	}
	r, err := asked(a).ReviewTrust(x.Store(), x.Name())
	if err != nil {
		t.Fatal(err)
	}
	var h []AppFacts
	for _, row := range reviewed(t, a, x, r).Dependencies {
		if row.Off {
			h = append(h, *row.App)
		}
	}
	if len(h) != 2 || h[0].Name != "photos" || !h[0].Running || len(h[1].Problems) != 1 || h[1].Problems[0].Text != "the app albums isn't installed" || !strings.Contains(h[1].Problems[0].Fix, "autono apps add albums") {
		t.Fatalf("the first review doesn't show what it holds: %+v", h)
	}
}

func TestAFailedReopenStaysAProblemUntilTheAppRuns(t *testing.T) {
	a := testApp(t)
	judge := judgingOnChange(t, a)
	retryingAppsSoon(t)
	p := photosApp(t, a)
	touch(t, p.broken)
	keepAppOpen(a, "photos")
	held := &appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{a.graph.externalApp("photos")}}
	if err := a.graph.writer.apply(held); err != nil {
		t.Fatal(err)
	}
	keepAppOpen(a, "photos")
	if err := a.graph.writer.apply(appsReleased{held}); err != nil {
		t.Fatal(err)
	}
	keepAppOpen(a, "photos")
	view := func() AppFacts {
		t.Helper()
		return ok(asked(a).AppView("photos"))(t)
	}
	told := func() int {
		f, err := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range f.Notifications {
			if strings.HasPrefix(x.Title, "can't keep photos open: its start script failed") && strings.Contains(x.Title, "no disk") {
				n++
			}
		}
		return n
	}
	waitUntil(t, "a second try", func() bool { return starts(p.starts) >= 2 })
	if judge(); problemSaying(view().Problems, "can't keep photos open") == nil || told() != 1 {
		t.Fatalf("the failed reopen isn't shown, or told once: %+v, %d notifications", view(), told())
	}
	tried := starts(p.starts)
	waitUntil(t, "another try", func() bool { return starts(p.starts) > tried })
	if judge(); told() != 1 {
		t.Fatalf("a failure that goes on: %d notifications", told())
	}
	_ = os.Remove(p.broken)
	waitUntil(t, "it to be opened", func() bool { return len(view().Problems) == 0 })
	keepAppOpen(a, "photos")
	if v := view(); !v.Running || len(v.Problems) > 0 {
		t.Fatalf("not reopened once it could be: %+v", v)
	}
}

func untilExists(gate string) string {
	return "while [ ! -e '" + gate + "' ] && kill -0 " + strconv.Itoa(os.Getpid()) + " 2>/dev/null; do sleep 0.01; done\n"
}

func TestAClosedRecordFromBeforeIsKept(t *testing.T) {
	a := testApp(t)
	photosApp(t, a)
	dir := filepath.Join(a.Layout.Locks(), "apps", "photos")
	if err := os.MkdirAll(filepath.Join(dir, "holders"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"closed": "was running", "reopen-failed": "its start script failed", "guard.lock": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(locksInMemory(a, nil), appRecordsInState(a, nil)); err != nil {
		t.Fatal(err)
	}
	restarted(a)
	if c := a.graph.externalApp("photos").closed.Load(); c == nil || !c.WasRunning {
		t.Fatalf("the record: %+v", c)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the files stayed: %v", err)
	}
}

func keepAppOpen(a *App, name string) {
	e := a.graph.externalApp(name)
	read := func() {
		_ = ranByHand(a, e.checker)
	}
	read()
	_ = actsOnItsGoal(a.graph, e)
	read()
}

func retryingAppsSoon(t *testing.T) {
	was := appRetry
	appRetry = 20 * time.Millisecond
	t.Cleanup(func() { appRetry = was })
}

func TestAStreamIsJudgedWithTheAppsItNeedsByTheWalk(t *testing.T) {
	a := testApp(t)
	w := addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addApp(t, a, "cal-app", "true\n", "true\n", true)
	a.LoadInstallations()
	s, app := a.graph.at(Streams, "cal").(*Stream), a.graph.externalApp("cal-app")
	if err := fails(a, "cal", "the calendar went away"); err != nil {
		t.Fatal(err)
	}
	sets(a.graph, func(is state.Write) { app.running.Store(is, &runningRead{}) })
	judged := func() []string {
		var out []string
		for _, p := range statusNow(s).Combined {
			out = append(out, p.What.String())
		}
		return out
	}
	if got := judged(); !slices.Equal(got, []string{"the stream cal needs the app cal-app running, and it isn't", "the stream cal is failing: the calendar went away"}) {
		t.Fatalf("closed and not held: %q", got)
	}
	if _, err := asked(a).SetEnabled(Streams, w.Name(), false); err != nil {
		t.Fatal(err)
	}
	if got := judged(); got != nil {
		t.Fatalf("paused, the stream reads nothing, so says only its pause: %q", got)
	}
	if _, err := asked(a).SetEnabled(Streams, w.Name(), true); err != nil {
		t.Fatal(err)
	}
	sets(a.graph, func(is state.Write) {
		app.claims.Store(is, &pointers[appClaim]{{&appsClaimed{by: newAutomation("backup")}, true}})
	})
	if got := judged(); got != nil {
		t.Fatalf("held closed, the stream's failure is the hold's: %q", got)
	}
}

func appRunning(a *App, name string) bool {
	e := a.graph.externalApp(name)
	def, p := e.trustedDefinition()
	if p != nil {
		return false
	}
	running, err := def.IsRunning(context.Background())
	return err == nil && running
}

func TestAnAppIsOpenedThoughWhatKeepsAnotherOpenIsUnknown(t *testing.T) {
	a := testApp(t)
	shortAppWait(t)
	p := photosApp(t, a)
	another := filepath.Join(t.TempDir(), "running")
	addApp(t, a, "another", "[ -e '"+another+"' ]\n", "touch '"+another+"'\n", true)
	g := pipelineOf(t, a).a.graph
	trustedProgram(t, a, "uses", "needs: [another]\n", "true\n")
	setEnabled(t, a, "uses", true)
	worked(t, g.says(t.Context(), aCheck.to(g.externalApp("another"))))
	waitUntil(t, "the app it needs opened", func() bool { _, err := os.Stat(another); return err == nil })
	g.sequencer.Going.Wait()
	if differ := listsDiffer(g); len(differ) > 0 {
		t.Errorf("lists that don't match the triggers: %q", differ)
	}
	must(t, errors.Join(os.Remove(p.marker), os.Remove(another)))
	worked(t, g.appliesAndSettles(t.Context(), &changeOf[*automation]{g.automation("uses"), func(_ state.Write, n *automation) error {
		n.status = evaluating.NewOutput("broken", evaluating.Of1(evaluating.Fixed(0), func(int) *statustree.Status { panic("broken") }))
		return nil
	}}))
	changeSetting(t, a, "apps.keep-open", "false")
	for _, name := range []string{"photos", "another"} {
		worked(t, g.openApps(t.Context(), name))
		if !appRunning(a, name) {
			t.Errorf("%s isn't open, and nothing says so", name)
		}
	}
	if v := ok(asked(a).AppView("another"))(t); problemSaying(v.Problems, "can't decide for app another whether it should be open") == nil {
		t.Errorf("nothing says that whether another should be open is unknown: %+v", v.Problems)
	}
	if v := ok(asked(a).AppView("photos"))(t); len(v.Problems) > 0 {
		t.Errorf("what photos needs to know is known: %+v", v.Problems)
	}
}
