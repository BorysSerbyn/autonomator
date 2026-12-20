//go:build unix

package engine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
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
	desc := filepath.Join(src, store.AppFile)
	writeExe(t, src, "running", "[ -e '"+p.marker+"' ]\n")
	if err := os.WriteFile(desc, []byte("running: ./running\nstart: ./start\nstop: ./stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddExternalApp(store.Writers(), "photos", desc, false); err != nil {
		t.Fatal(err)
	}
	a.LoadInstallations()
	x, err := a.Installation(Apps, "photos")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	p.open(t)
	return p
}

func (p photos) open(t *testing.T) {
	t.Helper()
	touch(t, p.marker)
}

func trustedProgram(t *testing.T, a *App, name, desc, body string) *Automation {
	t.Helper()
	src := t.TempDir()
	writeExe(t, src, "prog", body)
	path := filepath.Join(src, "routine.yaml")
	if err := os.WriteFile(path, []byte("executable: ./prog\nwrites: false\n"+desc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeAdd(a, name, path, false); err != nil {
		t.Fatal(err)
	}
	x, err := a.Runnable(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	return x
}

func holder(t *testing.T, a *App, name string) (x *Automation, release func()) {
	t.Helper()
	gate := filepath.Join(t.TempDir(), "go")
	x = trustedProgram(t, a, name, "holds: [photos]\n", untilExists(gate))
	return x, func() {
		if err := os.WriteFile(gate, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func inBackground(a *App, x *Automation, dryRun bool) chan error {
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(context.Background(), x, RunOptions{DryRun: dryRun})
		done <- err
	}()
	return done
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
	FastPolls(t)
	a := testApp(t)
	p := photosApp(t, a)
	backup, release := holder(t, a, "backup")
	viewer := trustedProgram(t, a, "viewer", "needs: [photos]\n", "true\n")
	if _, err := (settings.Store{Path: a.Layout.Config(), Extra: backup.Settings()}).Set("routines.backup.enabled", "true"); err != nil {
		t.Fatal(err)
	}
	if keepAppOpen(a.reloaded(t), "photos"); starts(p.stops) != 0 {
		t.Fatal("the keeper quit an app a routine holds")
	}
	held := inBackground(a, backup, false)
	eventually(t, "backup never held photos closed", func() bool { return starts(p.stops) == 1 && !a.ExternalAppRunning("photos") })

	needing := inBackground(a, viewer, false)
	eventually(t, "viewer isn't waiting for photos", func() bool {
		r := lastRunOf(a, "viewer")
		return r != nil && r.Outcome == runstatus.OutcomeQueued && r.Reason == "waiting for photos: backup holds it closed"
	})
	if _, err := (settings.Store{Path: a.Layout.Config(), Extra: viewer.Settings()}).Set("routines.viewer.enabled", "true"); err != nil {
		t.Fatal(err)
	}
	keepAppOpen(a.reloaded(t), "photos")
	if err := a.openUnheld(context.Background(), "photos"); err == nil || !strings.Contains(err.Error(), "held closed by backup") {
		t.Fatalf("opened while held: %v", err)
	}
	if starts(p.starts) != 0 {
		t.Fatal("photos was opened while held")
	}

	release()
	finished(t, held)
	finished(t, needing)
	if starts(p.starts) != 1 || !a.ExternalAppRunning("photos") {
		t.Fatalf("photos wasn't reopened once: %d starts", starts(p.starts))
	}

	if err := os.Remove(p.marker); err != nil {
		t.Fatal(err)
	}
	finished(t, inBackground(a, backup, false))
	if starts(p.starts) != 1 || starts(p.stops) != 1 {
		t.Fatalf("a hold of a closed app opened or quit it: %d starts, %d stops", starts(p.starts), starts(p.stops))
	}
	p.open(t)
	if _, err := a.Run(context.Background(), backup, RunOptions{DryRun: true}); err != nil || starts(p.stops) != 1 {
		t.Fatalf("a dry run held photos: %v, %d stops", err, starts(p.stops))
	}
}

func TestAHoldWaitsForRunsThatNeedTheApp(t *testing.T) {
	FastPolls(t)
	a := testApp(t)
	p := photosApp(t, a)
	gate := filepath.Join(t.TempDir(), "go")
	viewer := trustedProgram(t, a, "viewer", "needs: [photos]\n", untilExists(gate))
	backup, release := holder(t, a, "backup")
	release()
	needing := inBackground(a, viewer, false)
	eventually(t, "viewer never started", func() bool { r := lastRunOf(a, "viewer"); return r != nil && r.Outcome == runstatus.OutcomeRunning })
	holding := inBackground(a, backup, false)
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
	FastPolls(t)
	a := testApp(t)
	p := photosApp(t, a)
	backup, releaseBackup := holder(t, a, "backup")
	sync, releaseSync := holder(t, a, "sync")
	first := inBackground(a, backup, false)
	eventually(t, "backup never held photos", func() bool { return len(a.heldBy("photos")) == 1 })
	second := inBackground(a, sync, false)
	eventually(t, "the holds didn't overlap", func() bool { return slices.Equal(a.heldBy("photos"), []string{"backup", "sync"}) })

	releaseBackup()
	finished(t, first)
	if starts(p.starts) != 0 || a.ExternalAppRunning("photos") {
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
	if err := os.Remove(p.marker); err != nil {
		t.Fatal(err)
	}
	live, err := a.claimsOn("photos").Hold("live")
	if err != nil {
		t.Fatal(err)
	}
	a.changeClosed("photos", &closedApp{WasRunning: true})
	keepAppOpen(a, "photos")
	if starts(p.starts) != 0 {
		t.Fatal("reopened while a hold remained")
	}
	live()
	keepAppOpen(a, "photos")
	if starts(p.starts) != 1 || len(a.graph.closedApps()) != 0 {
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
		_, _, err := a.Add(context.Background(), store.Writers(), "backup", desc, false)
		return err
	}
	if err := add("needs: [photos]\nholds: [photos]\n"); err == nil || !strings.Contains(err.Error(), "both needs and holds photos") {
		t.Fatalf("added a program that needs and holds one app: %v", err)
	}
	lens := pluginapi.Plugin{Name: "lens", Dependencies: []pluginapi.Dependency{pluginapi.App("photos")}, InProcess: &pluginapi.InProcess{Serve: serving("lens")}}
	shutter := pluginapi.Plugin{Name: "shutter", Dependencies: []pluginapi.Dependency{pluginapi.App("photos").Off()}, InProcess: &pluginapi.InProcess{Serve: serving("shutter")}}
	b := permApp(t, "", lens, shutter)
	both := writePrompt(t, b, "both", "autonomator.servers: [lens, shutter]\n")
	if !slices.ContainsFunc(b.Assess(both).Problems(), func(p problem.Problem) bool {
		return strings.HasPrefix(p.What.String(), "both: needs the app photos running and holds it closed")
	}) {
		t.Fatalf("a routine whose plugins need and hold one app: %+v", b.Assess(both).Problems())
	}
	if err := add("holds: [photos, albums]\n"); err != nil {
		t.Fatal(err)
	}
	x, err := a.Runnable("backup")
	if err != nil {
		t.Fatal(err)
	}
	r, err := a.ReviewTrust(x)
	if err != nil {
		t.Fatal(err)
	}
	var h []AppFacts
	for _, row := range reviewOf(t, a, x, r).Dependencies {
		if row.Off {
			h = append(h, *row.App)
		}
	}
	if len(h) != 2 || h[0].Name != "photos" || !h[0].Running || len(h[1].Problems) != 1 || h[1].Problems[0].Text != "the app albums isn't installed" || !strings.Contains(h[1].Problems[0].Fix, "autono apps add albums") {
		t.Fatalf("the first review doesn't show what it holds: %+v", h)
	}
}

func TestAFailedReopenStaysAProblemUntilTheAppRuns(t *testing.T) {
	FastPolls(t)
	a := testApp(t)
	judgingOnChange(t, a)
	p := photosApp(t, a)
	touch(t, p.broken)
	finished(t, inBackground(a, trustedProgram(t, a, "backup", "holds: [photos]\n", "true\n"), false))
	view := func() AppFacts {
		t.Helper()
		b := a.reloaded(t)
		d, err := b.FindExternalApp("photos")
		if err != nil {
			t.Fatal(err)
		}
		return ok(b.AppView(d.Name()))(t)
	}
	told := func() int {
		f, err := a.Notifications()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range f.Notifications {
			if strings.HasPrefix(x.Title, "the app photos couldn't be opened") && strings.Contains(x.Title, "no disk") {
				n++
			}
		}
		return n
	}
	if p := problemSaying(view().Problems, "couldn't be opened"); p == nil || p.Fix != "autono apps open photos" || told() != 1 {
		t.Fatalf("the failed reopen isn't shown, or told once: %+v, %d notifications", view(), told())
	}

	keepAppOpen(a.reloaded(t), "photos")
	if starts(p.starts) != 1 {
		t.Fatalf("tried again at once: %d starts", starts(p.starts))
	}
	retryingAppsAtOnce(t)
	keepAppOpen(a.reloaded(t), "photos")
	if starts(p.starts) != 2 || told() != 1 {
		t.Fatalf("a second failure: %d starts, %d notifications", starts(p.starts), told())
	}
	_ = os.Remove(p.broken)
	keepAppOpen(a.reloaded(t), "photos")
	if v := view(); starts(p.starts) != 3 || !v.Running || len(v.Problems) > 0 {
		t.Fatalf("not reopened once it could be: %d starts, %+v", starts(p.starts), v)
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
	if c, failed := a.closedRecord("photos"), a.graph.externalApp("photos").openFailed.Load(); c == nil || !c.WasRunning || failed == nil || failed.Why.String() != "its start script failed" {
		t.Fatalf("the record: %+v, %+v", c, failed)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the files stayed: %v", err)
	}
}

func keepAppOpen(a *App, name string) {
	e := a.graph.externalApp(name)
	if m, err := readApp(context.Background(), a, e); err == nil {
		_ = a.graph.loop.apply(m)
	}
	_ = e.react(context.Background(), a)
}

func retryingAppsAtOnce(t *testing.T) {
	was := appRetry
	appRetry = 0
	t.Cleanup(func() { appRetry = was })
}
