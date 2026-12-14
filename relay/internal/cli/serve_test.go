package cli

import (
	"bytes"
	"context"
	"errors"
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
	var execErr error
	stopServing := func() {}
	r.app.Releases, r.app.Client, r.app.Platform = release.Releases(), release.Client(), fakerelease.Platform
	r.app.Exec = func(path string, env []string) error {
		b, _ := os.ReadFile(path)
		started = append(started, strings.TrimSpace(string(b))+" "+env[len(env)-1])
		stopServing()
		return execErr
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	serve := func() int {
		started = nil
		var ctx context.Context
		ctx, stopServing = context.WithTimeout(context.Background(), 10*time.Second)
		defer stopServing()
		return r.app.Run(ctx, []string{"serve"})
	}
	handedOff := "#!/bin/sh\necho 9.0.0 AUTONO_RELAY_HANDED_OFF=6.2.0"
	dir := filepath.Join(r.app.Paths.State, "update")
	if code := serve(); code != 0 || strings.Join(started, "|") != handedOff {
		t.Fatalf("%d %q %s", code, started, logged.String())
	}

	_ = os.Remove(filepath.Join(dir, "attempt"))
	execErr = errors.New("exec format error")
	if code := serve(); code != 0 || len(started) != 1 || !strings.Contains(logged.String(), "start autono-relay 9.0.0: exec format error") {
		t.Fatalf("a failed exec doesn't keep it serving: %d %q %s", code, started, logged.String())
	}

	execErr = nil
	if code := serve(); code != 0 || strings.Join(started, "|") != handedOff {
		t.Fatalf("not handed off on start: %d %q", code, started)
	}

	stop, cancelStop := context.WithCancel(context.Background())
	cancelStop()
	started = nil
	if code := r.app.Run(stop, []string{"serve"}); code != 0 || started != nil || !strings.Contains(logged.String(), "autono-relay 9.0.0 didn't start here") {
		t.Fatalf("an update that never became healthy started again: %d %q", code, started)
	}

	t.Setenv("AUTONO_RELAY_HANDED_OFF", "6.2.0")
	_ = os.Remove(filepath.Join(dir, "bad"))
	_ = os.WriteFile(filepath.Join(dir, "autono-relay-9.0.0-"+fakerelease.Platform+".tar.gz"), fakerelease.Archive("9.0.0", fakerelease.Script("9.0.0")), 0o600)
	if code := r.app.Run(stop, []string{"serve"}); code != 0 || started != nil {
		t.Fatalf("handed off again: %d %q", code, started)
	}

	_ = config.Config{Listen: "127.0.0.1:0", AutoUpdate: new(false)}.Save(r.app.Paths.File())
	t.Setenv("AUTONO_RELAY_HANDED_OFF", "")
	if code := r.app.Run(stop, []string{"serve"}); code != 0 || started != nil {
		t.Fatalf("handed off with auto-update off: %d %q", code, started)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != "autono-relay" {
		t.Fatalf("kept with auto-update off: %v", entries)
	}
}

func TestACleanStopSoonAfterAHandOffIsntAFailedStart(t *testing.T) {
	r := newRun(t)
	var u auth.Users
	_ = u.SetPassword("me", auth.Admin, "correct horse battery")
	_ = u.Save(r.app.Paths.Users())
	_, _ = sshkey.Ensure(r.app.Paths.Key())
	_ = config.Config{Listen: "127.0.0.1:0"}.Save(r.app.Paths.File())
	release := fakerelease.New("9.0.0")
	defer release.Close()
	r.app.Releases, r.app.Client, r.app.Platform = release.Releases(), release.Client(), fakerelease.Platform
	var started []string
	stopServing := func() {}
	r.app.Exec = func(path string, _ []string) error {
		started = append(started, path)
		stopServing()
		return nil
	}
	dir := filepath.Join(r.app.Paths.State, "update")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "attempt"), []byte("9.0.0"), 0o600)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	builtIn := r.app.Version
	r.app.Version = "9.0.0"
	t.Setenv("AUTONO_RELAY_HANDED_OFF", builtIn)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if code := r.app.Run(ctx, []string{"serve"}); code != 0 || !strings.Contains(logged.String(), "9.0.0 serving on http://") {
		t.Fatalf("%d %s", code, logged.String())
	}
	r.app.Version = builtIn
	t.Setenv("AUTONO_RELAY_HANDED_OFF", "")
	_ = os.WriteFile(filepath.Join(dir, "autono-relay-9.0.0-"+fakerelease.Platform+".tar.gz"), fakerelease.Archive("9.0.0", fakerelease.Script("9.0.0")), 0o600)
	restarted, cancelRestart := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelRestart()
	stopServing = cancelRestart
	if code := r.app.Run(restarted, []string{"serve"}); code != 0 || strings.Contains(logged.String(), "didn't start here") || len(started) != 1 {
		t.Fatalf("a release stopped cleanly was taken for one that died: %d %q %s", code, started, logged.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "bad")); err == nil {
		t.Fatal("marked bad")
	}
}
