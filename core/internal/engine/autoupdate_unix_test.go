//go:build unix

package engine

import (
	"context"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestTheDaemonStartsAnUpdateOnceHoweverSoonItWakesAgain(t *testing.T) {
	a := testApp(t)
	t.Setenv("INVOCATION_ID", "")
	origBlocked, origCmd, origVersion, origRead := autoBlocked, updateCommand, product.Version, readLatestRelease
	t.Cleanup(func() {
		autoBlocked, updateCommand, product.Version, readLatestRelease = origBlocked, origCmd, origVersion, origRead
	})
	product.Version = "1.0.0"
	autoBlocked = func() string { return "" }
	readLatestRelease = func(context.Context, *App) error { return nil }
	var started atomic.Int32
	updateCommand = func(*App, []string) (*exec.Cmd, error) {
		started.Add(1)
		return exec.Command(os.Args[0], "-test.run=^$"), nil
	}
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\n", "true\n")
	startDaemon(t, a, "backup")

	found := func() {
		t.Helper()
		if err := a.change(&releaseRead{update.Reading{At: time.Now(), Latest: "v2.0.0", Downloadable: true}}); err != nil {
			t.Fatal(err)
		}
	}
	found()
	waitUntil(t, "the update to start", func() bool { return started.Load() > 0 })
	found()
	time.Sleep(500 * time.Millisecond)
	if n := started.Load(); n != 1 {
		t.Fatalf("the update started %d times", n)
	}
}
