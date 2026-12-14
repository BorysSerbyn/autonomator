package update_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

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

func (i *install) prepare(t *testing.T) *update.Ready {
	t.Helper()
	ready, err := i.Prepare(context.Background())
	if err != nil || ready == nil {
		t.Fatalf("nothing to hand off to: %v", err)
	}
	return ready
}

func (i *install) none(t *testing.T, says string) {
	t.Helper()
	ready, err := i.Prepare(context.Background())
	if ready != nil || (says == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), says) {
		t.Fatalf("%+v %v", ready, err)
	}
}

func (i *install) archive(t *testing.T, version string) string {
	t.Helper()
	return filepath.Join(i.Dir, "autono-relay-"+version+"-"+fakerelease.Platform+".tar.gz")
}

func execed(t *testing.T, ready *update.Ready) string {
	t.Helper()
	var ran []byte
	if err := ready.Exec(func(path string) error {
		ran, _ = os.ReadFile(path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return string(ran)
}

func TestANewerReleaseIsStagedThenHandedOff(t *testing.T) {
	i := newInstall(t, "9.0.0")
	i.check(t)
	if i.Available() != "9.0.0" || i.Problem() != "" || i.staged != 1 {
		t.Fatalf("%q %q %d", i.Available(), i.Problem(), i.staged)
	}
	if got := i.files(t); len(got) != 1 || got[0] != filepath.Base(i.archive(t, "9.0.0")) {
		t.Fatalf("staged: %v", got)
	}
	if info, _ := os.Stat(i.Dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("%v", info.Mode())
	}
	ready := i.prepare(t)
	if info, _ := os.Stat(filepath.Join(i.Dir, "autono-relay")); ready.Version != "9.0.0" || info.Mode().Perm() != 0o755 {
		t.Fatalf("%s %v", ready.Version, info.Mode())
	}
	if ran := execed(t, ready); ran != string(fakerelease.Script("9.0.0")) {
		t.Fatalf("ran %q", ran)
	}

	i.release.Publish("9.1.0")
	i.check(t)
	if got := i.files(t); !slices.Equal(got, []string{"attempt", "autono-relay", filepath.Base(i.archive(t, "9.1.0"))}) {
		t.Fatalf("an older one kept: %v", got)
	}

	i.Current = "9.1.0"
	i.none(t, "")
	if got := i.files(t); !slices.Equal(got, []string{"attempt", "autono-relay"}) {
		t.Fatalf("what isn't newer is kept: %v", got)
	}
}

func TestOnlyTheLatestReleaseIsHandedOffTo(t *testing.T) {
	i := newInstall(t, "9.0.0")
	i.check(t)
	older, _ := os.ReadFile(i.archive(t, "9.0.0"))
	i.release.Publish("10.0.0")
	i.check(t)
	_ = os.WriteFile(i.archive(t, "9.0.0"), older, 0o600)
	if ready := i.prepare(t); ready.Version != "10.0.0" || execed(t, ready) != string(fakerelease.Script("10.0.0")) {
		t.Fatalf("handed off to %s", ready.Version)
	}
	i.Healthy()

	_ = os.WriteFile(i.archive(t, "9.0.0"), older, 0o600)
	_ = os.Remove(i.archive(t, "10.0.0"))
	i.none(t, "")
	if _, err := os.Stat(i.archive(t, "9.0.0")); err == nil {
		t.Fatal("an older release planted back is kept")
	}

	i.check(t)
	i.release.Publish("9.0.0")
	i.none(t, "")
	if got := i.files(t); !slices.Equal(got, []string{"autono-relay"}) {
		t.Fatalf("a retracted release kept: %v", got)
	}
}

func TestOnlyAGenuineReleaseIsStaged(t *testing.T) {
	root := "autono-relay-9.0.0-linux-amd64/"
	for _, c := range []struct {
		name, says string
		change     func(*install)
	}{
		{"a checksum mismatch", "checksum mismatch", func(i *install) {
			i.release.SetSums(fakerelease.Sum([]byte("tampered")) + "  autono-relay-9.0.0-linux-amd64.tar.gz\n")
		}},
		{"no entry", "SHA256SUMS doesn't list autono-relay-9.0.0-linux-amd64.tar.gz", func(i *install) {
			i.release.SetSums(fakerelease.Sum([]byte("x")) + "  autonomator-9.0.0-linux-amd64.tar.gz\n")
		}},
		{"a redirect off https", "not GitHub's release hosts", func(i *install) {
			i.release.RedirectTo("http://" + strings.TrimPrefix(i.release.URL, "https://") + "/assets/" + i.release.Asset())
		}},
		{"a redirect to another https host", "redirected to https://localhost", func(i *install) {
			i.release.RedirectTo("https://localhost:" + i.release.URL[strings.LastIndex(i.release.URL, ":")+1:] + "/assets/" + i.release.Asset())
		}},
		{"a SHA256SUMS too large", "larger than expected", func(i *install) {
			i.release.SetSums(strings.Repeat("0", 70_000))
		}},
		{"an archive too large", "larger than expected", func(i *install) { i.Limit = 64 }},
		{"a symlinked binary", "isn't a regular file", func(i *install) {
			i.release.PublishArchive("9.0.0", fakerelease.Pack(fakerelease.File{Name: root + "bin/autono-relay", Link: "/bin/sh"}))
		}},
		{"a path out of the archive", "unsafe path", func(i *install) {
			i.release.PublishArchive("9.0.0", fakerelease.Pack(fakerelease.File{Name: "../../bin/autono-relay", Body: fakerelease.Script("9.0.0")}))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			i := newInstall(t, "9.0.0")
			c.change(i)
			i.check(t)
			if i.staged != 0 || !strings.Contains(i.Problem(), c.says) {
				t.Fatalf("%d %q", i.staged, i.Problem())
			}
			if got := i.files(t); len(got) != 0 {
				t.Fatalf("left: %v", got)
			}
		})
	}
}

func TestTheHandOffChecksTheReleaseAgain(t *testing.T) {
	i := newInstall(t, "9.0.0")
	i.check(t)
	i.release.Close()
	i.none(t, "waits for the release to be checked")
	if _, err := os.Stat(i.archive(t, "9.0.0")); err != nil {
		t.Fatal("an unreachable release dropped what's staged")
	}

	for _, c := range []struct {
		name, says string
		plant      func(path string)
	}{
		{"a planted archive", "checksum mismatch", func(path string) {
			_ = os.WriteFile(path, fakerelease.Archive("9.0.0", []byte("#!/bin/sh\necho planted\n")), 0o600)
		}},
		{"a symlink", "not a regular file", func(path string) {
			b, _ := os.ReadFile(path)
			elsewhere := filepath.Join(filepath.Dir(filepath.Dir(path)), "elsewhere.tar.gz")
			_ = os.WriteFile(elsewhere, b, 0o600)
			_ = os.Remove(path)
			_ = os.Symlink(elsewhere, path)
		}},
		{"a FIFO", "not a regular file", func(path string) {
			_ = os.Remove(path)
			_ = syscall.Mkfifo(path, 0o600)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			i := newInstall(t, "9.0.0")
			i.check(t)
			c.plant(i.archive(t, "9.0.0"))
			i.none(t, c.says)
			if got := i.files(t); len(got) != 0 {
				t.Fatalf("kept: %v", got)
			}
		})
	}

	i = newInstall(t, "9.0.0")
	i.check(t)
	ready := i.prepare(t)
	_ = os.WriteFile(filepath.Join(i.Dir, "autono-relay"), []byte("#!/bin/sh\necho swapped\n"), 0o755)
	ran := false
	if err := ready.Exec(func(string) error { ran = true; return nil }); ran || err == nil || !strings.Contains(err.Error(), "changed after it was checked") {
		t.Fatalf("%v %v", ran, err)
	}
}

func TestAnUpdateThatNeverBecameHealthyIsNotStartedAgain(t *testing.T) {
	i := newInstall(t, "9.0.0")
	i.check(t)
	if err := i.prepare(t).Exec(func(string) error { return errors.New("exec format error") }); err == nil {
		t.Fatal("no error")
	}
	if slices.Contains(i.files(t), "attempt") {
		t.Fatal("a failed exec counts as an attempt")
	}

	execed(t, i.prepare(t))
	i.Healthy()
	execed(t, i.prepare(t))

	i.none(t, "autono-relay 9.0.0 didn't start here, so it stays on 6.2.0 until a newer release (delete "+filepath.Join(i.Dir, "bad"))
	downloads := i.release.Downloads()
	i.check(t)
	if i.staged != 1 || i.release.Downloads() != downloads || !strings.Contains(i.Problem(), "didn't start here") {
		t.Fatalf("%d %d %q", i.staged, i.release.Downloads()-downloads, i.Problem())
	}

	i.release.Publish("9.0.1")
	i.check(t)
	if i.staged != 2 || i.Problem() != "" {
		t.Fatalf("a newer release isn't staged: %q", i.Problem())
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
	i.none(t, "")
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

func TestAFailedCheckIsRetriedSooner(t *testing.T) {
	waits := func(i *install, n int) []time.Duration {
		ctx, cancel := context.WithCancel(context.Background())
		var got []time.Duration
		i.After = func(d time.Duration) <-chan time.Time {
			got = append(got, d)
			ch := make(chan time.Time, 1)
			if len(got) < n {
				ch <- time.Time{}
			} else {
				cancel()
			}
			return ch
		}
		i.Run(ctx)
		return got
	}
	i := newInstall(t, "9.0.0")
	i.release.Close()
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour}
	if got := waits(i, len(want)); !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
	i = newInstall(t, "6.2.0")
	if got := waits(i, 1); !slices.Equal(got, []time.Duration{update.Every}) {
		t.Fatalf("%v", got)
	}
}
