//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type photos struct {
	marker, starts, stops string
}

func photosApp(t *testing.T, a *App) photos {
	t.Helper()
	tmp := t.TempDir()
	p := photos{marker: filepath.Join(tmp, "running"), starts: filepath.Join(tmp, "starts"), stops: filepath.Join(tmp, "stops")}
	src := t.TempDir()
	writeExe(t, src, "start", "echo >> '"+p.starts+"'; touch '"+p.marker+"'\n")
	writeExe(t, src, "stop", "echo >> '"+p.stops+"'; rm -f '"+p.marker+"'\n")
	desc := filepath.Join(src, apps.DescriptionFile)
	if err := os.WriteFile(desc, []byte("process: Photos\nstart: ./start\nstop: ./stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := a.AddExternalApp("photos", desc, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(ExternalAppInstallation(d)); err != nil {
		t.Fatal(err)
	}
	a.Processes = apps.Processes{Wait: time.Second, Running: func(string) bool { _, err := os.Stat(p.marker); return err == nil }}
	p.open(t)
	return p
}

func (p photos) open(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(p.marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func trustedProgram(t *testing.T, a *App, name, desc, body string) *Hook {
	t.Helper()
	src := t.TempDir()
	writeExe(t, src, "prog", body)
	path := filepath.Join(src, programs.DescriptionFile)
	if err := os.WriteFile(path, []byte("executable: ./prog\nwrites: false\n"+desc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := programs.In(a.Layout.Programs()).Add(name, path, false); err != nil {
		t.Fatal(err)
	}
	x, err := a.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	return x
}

func holder(t *testing.T, a *App, name string) (x *Hook, release func()) {
	t.Helper()
	gate := filepath.Join(t.TempDir(), "go")
	x = trustedProgram(t, a, name, "holds: [photos]\n", "while [ ! -e '"+gate+"' ]; do sleep 0.01; done\n")
	return x, func() {
		if err := os.WriteFile(gate, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func inBackground(a *App, x *Hook, dryRun bool) chan error {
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
	if (&appKeeper{}).keep(context.Background(), a.reloaded(t), time.Now()); starts(p.stops) != 0 {
		t.Fatal("the keeper quit an app a routine holds")
	}
	held := inBackground(a, backup, false)
	eventually(t, "backup never held photos closed", func() bool { return starts(p.stops) == 1 && !a.ExternalAppRunning("photos") })

	needing := inBackground(a, viewer, false)
	eventually(t, "viewer isn't waiting for photos", func() bool {
		r := a.lastRun("viewer")
		return r != nil && r.Outcome == runstatus.OutcomeQueued && r.Reason == "waiting for photos: backup holds it closed"
	})
	if _, err := (settings.Store{Path: a.Layout.Config(), Extra: viewer.Settings()}).Set("routines.viewer.enabled", "true"); err != nil {
		t.Fatal(err)
	}
	(&appKeeper{}).keep(context.Background(), a.reloaded(t), time.Now())
	if err := a.OpenExternalApp(context.Background(), "photos"); err == nil || !strings.Contains(err.Error(), "held closed by backup") {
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
	if _, err := a.Run(context.Background(), backup, RunOptions{DryRun: true}); err != nil || starts(p.stops) != 1 || !a.ExternalAppRunning("photos") {
		t.Fatalf("a dry run held photos: %v, %d stops", err, starts(p.stops))
	}
}

func TestAHoldWaitsForRunsThatNeedTheApp(t *testing.T) {
	FastPolls(t)
	a := testApp(t)
	p := photosApp(t, a)
	gate := filepath.Join(t.TempDir(), "go")
	viewer := trustedProgram(t, a, "viewer", "needs: [photos]\n", "while [ ! -e '"+gate+"' ]; do sleep 0.01; done\n")
	backup, release := holder(t, a, "backup")
	release()
	needing := inBackground(a, viewer, false)
	eventually(t, "viewer never started", func() bool { r := a.lastRun("viewer"); return r != nil && r.Outcome == runstatus.OutcomeRunning })
	holding := inBackground(a, backup, false)
	eventually(t, "backup isn't waiting for viewer", func() bool {
		r := a.lastRun("backup")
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

func TestADeadHoldersAppIsReopenedOnceNoHolderLives(t *testing.T) {
	a := testApp(t)
	p := photosApp(t, a)
	if err := os.Remove(p.marker); err != nil {
		t.Fatal(err)
	}
	h := apps.HoldsOf(a.Layout.Locks(), "photos")
	unguard, err := h.Guard(true)
	if err != nil {
		t.Fatal(err)
	}
	_, dead, err := h.Hold("crashed")
	if err != nil {
		t.Fatal(err)
	}
	_, live, err := h.Hold("live")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.WriteRecord(true); err != nil {
		t.Fatal(err)
	}
	unguard()
	dead()
	if err := os.WriteFile(filepath.Join(a.Layout.Locks(), "apps", "photos", "holders", "crashed.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	recoverHolds(context.Background(), a)
	if starts(p.starts) != 0 {
		t.Fatal("reopened while a live holder remained")
	}
	live()
	recoverHolds(context.Background(), a)
	if starts(p.starts) != 1 || len(apps.ClosedApps(a.Layout.Locks())) != 0 {
		t.Fatalf("not reopened once the last holder was gone: %d starts", starts(p.starts))
	}
}

func TestWhatAHoldIsTrustedWith(t *testing.T) {
	a := testApp(t)
	photosApp(t, a)
	src := t.TempDir()
	writeExe(t, src, "prog", "true\n")
	desc := filepath.Join(src, programs.DescriptionFile)
	add := func(file string) error {
		t.Helper()
		if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\n"+file), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := a.AddProgram("backup", desc, false)
		return err
	}
	if err := add("needs: [photos]\nholds: [photos]\n"); err == nil || !strings.Contains(err.Error(), "both needs and holds photos") {
		t.Fatalf("added a program that needs and holds one app: %v", err)
	}
	both := trustedProgram(t, a, "both", "needs: [photos]\nholds: [photos]\n", "true\n")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := a.Run(ctx, both, RunOptions{}); err == nil || !strings.Contains(err.Error(), "both needs and holds photos") {
		t.Fatalf("ran a program that needs and holds one app: %v", err)
	}
	if err := add("holds: [photos, albums]\n"); err != nil {
		t.Fatal(err)
	}
	x, err := a.Find("backup")
	if err != nil {
		t.Fatal(err)
	}
	r, err := a.ReviewTrust(x)
	if err != nil {
		t.Fatal(err)
	}
	if h := r.Out.Holds; len(h) != 2 || h[1].Name != "photos" || !h[1].Running || h[0].Problem != "it isn't installed" || !strings.Contains(h[0].Fix, "apps add albums") {
		t.Fatalf("the first review doesn't show what it holds: %+v", h)
	}
}
