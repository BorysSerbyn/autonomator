//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func updatingDaemon(t *testing.T) (*App, *atomic.Int32) {
	t.Helper()
	a := testApp(t)
	t.Setenv("INVOCATION_ID", "")
	origBlocked, origCmd, origVersion, origRead := autoBlocked, updateCommand, product.Version, readLatestRelease
	t.Cleanup(func() {
		autoBlocked, updateCommand, product.Version, readLatestRelease = origBlocked, origCmd, origVersion, origRead
	})
	product.Version = "1.0.0"
	autoBlocked = func() string { return "" }
	readLatestRelease = func(context.Context, *App) error { return nil }
	started := new(atomic.Int32)
	updateCommand = func(*App, []string) (*exec.Cmd, error) {
		started.Add(1)
		return exec.Command(os.Args[0], "-test.run=^$"), nil
	}
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\n", "true\n")
	startDaemon(t, a, "backup")
	return a, started
}

func TestTheDaemonStartsAnUpdateOnceHoweverSoonItWakesAgain(t *testing.T) {
	a, started := updatingDaemon(t)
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

func TestTheDaemonStartsNoUpdateBesideOneStartedByHand(t *testing.T) {
	a, started := updatingDaemon(t)
	asset, err := update.AssetName("2.0.0")
	if err != nil {
		t.Skip(err)
	}
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]update.Release{{Tag: "v2.0.0", Assets: []update.Asset{{Name: asset}}}})
	}))
	t.Cleanup(releases.Close)
	origPublic, origAPI, origToken := product.PublicReleases, product.ReleaseAPI, FindReleaseToken
	t.Cleanup(func() { product.PublicReleases, product.ReleaseAPI, FindReleaseToken = origPublic, origAPI, origToken })
	product.PublicReleases, product.ReleaseAPI = false, releases.URL
	FindReleaseToken = func(context.Context, string, string) (string, []string) { return "", nil }

	if _, err := a.Update(context.Background(), UpdateRequest{Log: io.Discard}); err == nil {
		t.Fatal("a test build installed an update")
	}
	time.Sleep(500 * time.Millisecond)
	if n := started.Load(); n != 0 {
		t.Fatalf("the daemon started %d updates beside the one started by hand", n)
	}
}
