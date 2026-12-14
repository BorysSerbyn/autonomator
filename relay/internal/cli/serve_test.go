package cli

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakerelease"
	"github.com/BorysSerbyn/autonomator/relay/internal/sshkey"
)

func TestServe(t *testing.T) {
	r := newRun(t)
	if code, out := r.do("serve"); code != 1 || !strings.Contains(out, "no "+r.app.Paths.Users()+", so no admin yet: run `autono-relay setup`") {
		t.Fatalf("%d %s", code, out)
	}
	var u auth.Users
	_ = u.SetPassword("me", auth.Admin, "correct horse battery")
	_ = u.Save(r.app.Paths.Users())
	if code, out := r.do("serve"); code != 1 || !strings.Contains(out, "no SSH key") {
		t.Fatalf("%d %s", code, out)
	}
	_, _ = sshkey.Ensure(r.app.Paths.Key())
	_ = config.Config{Listen: "0.0.0.0:0"}.Save(r.app.Paths.File())
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if code := r.app.Run(ctx, []string{"serve"}); code != 0 {
		t.Fatalf("%d %s", code, r.stderr.String())
	}
	if strings.Count(logged.String(), "without HTTPS in front of it") != 1 || !strings.Contains(logged.String(), "serving on http://") {
		t.Fatalf("%s", logged.String())
	}
}

func TestServeInstallsAReleaseAndHandsOffToIt(t *testing.T) {
	r := newRun(t)
	var u auth.Users
	_ = u.SetPassword("me", auth.Admin, "correct horse battery")
	_ = u.Save(r.app.Paths.Users())
	_, _ = sshkey.Ensure(r.app.Paths.Key())
	_ = config.Config{Listen: "127.0.0.1:0"}.Save(r.app.Paths.File())
	release := fakerelease.New("9.0.0")
	defer release.Close()
	var started []string
	stopServing := func() {}
	r.app.Releases, r.app.Client, r.app.Platform = release.Releases(), release.Client(), fakerelease.Platform
	r.app.Exec = func(path string, env []string) error {
		started = append(started, path+" "+env[len(env)-1])
		stopServing()
		return nil
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	next := filepath.Join(r.app.Paths.State, "update", "autono-relay")
	if code := r.app.Run(ctx, []string{"serve"}); code != 0 || ctx.Err() != nil {
		t.Fatalf("%d %v %s", code, ctx.Err(), r.stderr.String())
	}
	if strings.Join(started, "|") != next+" AUTONO_RELAY_HANDED_OFF=6.2.0" {
		t.Fatalf("%q %s", started, logged.String())
	}

	started = nil
	_ = os.Remove(next)
	ctx, stopServing = context.WithTimeout(context.Background(), 10*time.Second)
	defer stopServing()
	if code := r.app.Run(ctx, []string{"serve"}); code != 0 || strings.Join(started, "|") != next+" AUTONO_RELAY_HANDED_OFF=6.2.0" {
		t.Fatalf("not handed off on start: %d %q", code, started)
	}

	stop, cancelStop := context.WithCancel(context.Background())
	cancelStop()

	started = nil
	t.Setenv("AUTONO_RELAY_HANDED_OFF", "6.2.0")
	if code := r.app.Run(stop, []string{"serve"}); code != 0 || started != nil {
		t.Fatalf("handed off again: %d %q", code, started)
	}

	_ = config.Config{Listen: "127.0.0.1:0", AutoUpdate: new(false)}.Save(r.app.Paths.File())
	t.Setenv("AUTONO_RELAY_HANDED_OFF", "")
	if code := r.app.Run(stop, []string{"serve"}); code != 0 || started != nil {
		t.Fatalf("handed off with auto-update off: %d %q", code, started)
	}
	if entries, _ := os.ReadDir(filepath.Dir(next)); len(entries) != 1 || entries[0].Name() != "autono-relay" {
		t.Fatalf("kept with auto-update off: %v", entries)
	}
}
