package update_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/relay/internal/fakerelease"
	"github.com/BorysSerbyn/autonomator/relay/internal/update"
)

type install struct {
	*update.Checker
	release *fakerelease.Release
	staged  int
}

func newInstall(t *testing.T, version string) *install {
	t.Helper()
	release := fakerelease.New(version)
	t.Cleanup(release.Close)
	i := &install{release: release}
	i.Checker = &update.Checker{Releases: release.Releases(), Current: "6.2.0", Client: release.Client(), Auto: true,
		Dir: filepath.Join(t.TempDir(), "update"), Platform: fakerelease.Platform, Staged: func(context.Context) { i.staged++ }}
	return i
}

func (i *install) check(t *testing.T) {
	t.Helper()
	if err := i.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (i *install) files(t *testing.T) []string {
	t.Helper()
	entries, _ := os.ReadDir(i.Dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestANewerReleaseIsStagedThenHandedOff(t *testing.T) {
	i := newInstall(t, "9.0.0")
	i.check(t)
	if i.Available() != "9.0.0" || i.Problem() != "" || i.staged != 1 {
		t.Fatalf("%q %q %d", i.Available(), i.Problem(), i.staged)
	}
	if got := i.files(t); len(got) != 1 || got[0] != i.release.Asset() {
		t.Fatalf("staged: %v", got)
	}
	info, _ := os.Stat(i.Dir)
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("%v", info.Mode())
	}

	next, err := i.Prepare(context.Background())
	if err != nil || next != filepath.Join(i.Dir, "autono-relay") {
		t.Fatalf("%q %v", next, err)
	}
	b, _ := os.ReadFile(next)
	info, _ = os.Stat(next)
	if string(b) != string(fakerelease.Script("9.0.0")) || info.Mode().Perm() != 0o755 {
		t.Fatalf("%s %v", b, info.Mode())
	}

	i.release.Publish("9.1.0")
	i.check(t)
	if got := i.files(t); len(got) != 2 || got[0] != "autono-relay" || got[1] != i.release.Asset() {
		t.Fatalf("an older one kept: %v", got)
	}

	i.Current = "9.1.0"
	if next, err := i.Prepare(context.Background()); next != "" || err != nil {
		t.Fatalf("handed off to itself: %q %v", next, err)
	}
	if got := i.files(t); len(got) != 1 || got[0] != "autono-relay" {
		t.Fatalf("what isn't newer is kept: %v", got)
	}
}

func TestOnlyAGenuineReleaseIsStaged(t *testing.T) {
	for _, c := range []struct{ name, sums, says string }{
		{"a checksum mismatch", fakerelease.Sum([]byte("tampered")) + "  autono-relay-9.0.0-linux-amd64.tar.gz\n", "checksum mismatch"},
		{"no entry", fakerelease.Sum([]byte("x")) + "  autonomator-9.0.0-linux-amd64.tar.gz\n", "SHA256SUMS doesn't list autono-relay-9.0.0-linux-amd64.tar.gz"},
	} {
		t.Run(c.name, func(t *testing.T) {
			i := newInstall(t, "9.0.0")
			i.release.SetSums(c.sums)
			i.check(t)
			if i.staged != 0 || !strings.Contains(i.Problem(), c.says) || !strings.Contains(i.Problem(), "not installing it") {
				t.Fatalf("%d %q", i.staged, i.Problem())
			}
			if got := i.files(t); len(got) != 0 {
				t.Fatalf("left: %v", got)
			}
		})
	}
	i := newInstall(t, "9.0.0")
	i.release.RedirectTo("http://" + strings.TrimPrefix(i.release.URL, "https://") + "/assets/" + i.release.Asset())
	i.check(t)
	if i.staged != 0 || !strings.Contains(i.Problem(), "not GitHub's release hosts") {
		t.Fatalf("%d %q", i.staged, i.Problem())
	}
}

func TestTheHandOffChecksTheReleaseAgain(t *testing.T) {
	i := newInstall(t, "9.0.0")
	i.check(t)
	staged := filepath.Join(i.Dir, i.release.Asset())
	i.release.Close()
	if next, err := i.Prepare(context.Background()); next != "" || err == nil {
		t.Fatalf("handed off unchecked: %q %v", next, err)
	}
	if _, err := os.Stat(staged); err != nil {
		t.Fatal("an unreachable release dropped what's staged")
	}

	i = newInstall(t, "9.0.0")
	i.check(t)
	staged = filepath.Join(i.Dir, i.release.Asset())
	_ = os.WriteFile(staged, fakerelease.Archive("9.0.0", []byte("#!/bin/sh\necho planted\n")), 0o600)
	if next, err := i.Prepare(context.Background()); next != "" || err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("%q %v", next, err)
	}
	if got := i.files(t); len(got) != 0 {
		t.Fatalf("a planted binary kept: %v", got)
	}
}

func TestAStateFolderItCantWriteIsNotTried(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	i := newInstall(t, "9.0.0")
	parent := filepath.Dir(i.Dir)
	_ = os.Chmod(parent, 0o500)
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })
	i.check(t)
	if i.Available() != "9.0.0" || i.staged != 0 || i.release.Downloads() != 0 || !strings.Contains(i.Problem(), "its state folder can't hold it") {
		t.Fatalf("%q %d %d %q", i.Available(), i.staged, i.release.Downloads(), i.Problem())
	}
}

func TestWithoutAutoUpdateNothingIsDownloaded(t *testing.T) {
	i := newInstall(t, "9.0.0")
	i.check(t)
	i.Auto = false
	i.check(t)
	if next, err := i.Prepare(context.Background()); next != "" || err != nil {
		t.Fatalf("%q %v", next, err)
	}
	if got := i.files(t); len(got) != 0 {
		t.Fatalf("kept with auto-update off: %v", got)
	}
	downloads := i.release.Downloads()
	i.check(t)
	if i.Available() != "9.0.0" || i.release.Downloads() != downloads || i.staged != 1 {
		t.Fatalf("%q %d %d", i.Available(), i.release.Downloads(), i.staged)
	}

	i = newInstall(t, "6.3.0-rc1")
	i.check(t)
	i.release.Publish("6.1.0")
	i.check(t)
	if i.Available() != "" || i.release.Downloads() != 0 || i.staged != 0 {
		t.Fatalf("%q %d", i.Available(), i.release.Downloads())
	}
}
