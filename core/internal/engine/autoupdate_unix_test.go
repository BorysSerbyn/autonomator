//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
	readLatestRelease = func(context.Context, *App) (*releaseRead, error) { return nil, nil }
	started := new(atomic.Int32)
	updateCommand = func(Layout, []string) (*exec.Cmd, error) {
		started.Add(1)
		return exec.Command(os.Args[0], "-test.run=^$"), nil
	}
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\n", "true\n")
	startDaemon(t, a, "backup")
	return a, started
}

func TestTheDaemonStartsAnUpdateOnceHoweverSoonItsTriggeredAgain(t *testing.T) {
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

func TestAnUpdateIsntDecidedOnAgainAsItsAttemptIsRead(t *testing.T) {
	origVersion := product.Version
	t.Cleanup(func() { product.Version = origVersion })
	product.Version = "1.0.0"
	a := testApp(t)
	n := a.graph.appUpdate()
	n.blocked.Store(new(""))
	n.release.Store(&update.Reading{At: time.Now(), Latest: "v2.0.0", Downloadable: true})
	decided := func() bool {
		change, err := decideUpdate(context.Background(), a, func(time.Duration) {})
		if err != nil {
			t.Fatal(err)
		}
		return change != nil
	}
	if !decided() {
		t.Fatal("it decided on no update")
	}
	for range 2000 {
		at := time.Now()
		n.attempt.Store(&update.Attempt{})
		n.start.Store(&updateStarting{Tag: "v2.0.0", At: at})
		read := make(chan struct{})
		go func() {
			defer close(read)
			n.attempt.Store(&update.Attempt{Recorded: true, Progress: update.Progress{Tag: "v2.0.0", StartedAt: at, UpdatedAt: at}})
		}()
		again := decided()
		<-read
		if again {
			t.Fatal("it decided on the update that's starting again")
		}
	}
}

func TestAnUpdateThatCantStartIsShownAndNotTold(t *testing.T) {
	a, _ := updatingDaemon(t)
	updateCommand = func(Layout, []string) (*exec.Cmd, error) { return nil, errors.New("no executable") }
	if err := a.change(&releaseRead{update.Reading{At: time.Now(), Latest: "v2.0.0", Downloadable: true}}); err != nil {
		t.Fatal(err)
	}
	about := func() (out []runstatus.Reason) {
		for _, r := range judgedStatus(t, a, time.Now()).Reaching() {
			if r.Node == a.graph.appUpdate().Key() {
				out = append(out, r)
			}
		}
		return out
	}
	waitUntil(t, "the failed update to show", func() bool { return len(about()) > 0 })
	time.Sleep(500 * time.Millisecond)
	if rs := about(); len(rs) != 1 || rs[0].Health != runstatus.HealthAttention || rs[0].Text != "the update to v2.0.0 failed: no executable" {
		t.Fatalf("shown: %+v", rs)
	}
	if told := ok(asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}))(t).Notifications; slices.ContainsFunc(told, func(n notifications.Standing) bool {
		return strings.Contains(n.Title, "update") || strings.Contains(n.Title, "installed app")
	}) {
		t.Fatalf("told: %+v", told)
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

	if _, err := ownOf(a).Update(context.Background(), UpdateRequest{Log: io.Discard}); err == nil {
		t.Fatal("a test build installed an update")
	}
	time.Sleep(500 * time.Millisecond)
	if n := started.Load(); n != 0 {
		t.Fatalf("the daemon started %d updates beside the one started by hand", n)
	}
}
