//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestAnAppIsTrustedUntilItsScriptsChange(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	from := routineFiles(t, "app.yaml", "running: ./running\nstart: ./start\nstop: ./stop\n", "start", "true\n")
	stop := filepath.Join(filepath.Dir(from), "stop")
	must(t, os.WriteFile(stop, []byte("#!/bin/sh\ntrue\n"), 0o755))
	must(t, os.WriteFile(filepath.Join(filepath.Dir(from), "running"), []byte("#!/bin/sh\nexit 1\n"), 0o755))

	cliSays(t, cfg, "not trusted", "apps", "add", "photos", "--from", from)
	if review := cliJSON[views.AppView](t, cfg, "apps", "trust", "photos", "--check"); review.Trusted || review.RunningScript.Checksum == "" || review.Stop.Checksum == "" {
		t.Fatalf("a new app: %+v", review)
	}
	cliSays(t, cfg, "Trusted photos", "apps", "trust", "photos", "--yes")
	must(t, os.WriteFile(stop, []byte("#!/bin/sh\nexit 1\n"), 0o755))
	cliSays(t, cfg, "Updated the app photos", "apps", "update", "photos", "--from", from)
	if review := cliJSON[views.AppView](t, cfg, "apps", "trust", "photos", "--check"); review.Trusted ||
		!slices.Equal(review.Changes, []string{"has another stop script"}) {
		t.Fatalf("after its stop script changed: %+v", review)
	}
}
