//go:build unix

package programs

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
)

func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func source(t *testing.T, desc, body string) string {
	t.Helper()
	dir := t.TempDir()
	script(t, dir, "prog", body)
	path := filepath.Join(dir, DescriptionFile)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParse(t *testing.T) {
	p, err := Parse("backup", "description: Backs up\nexecutable: ./prog\nwrites: true\nschedule: \"0 9 * * *\"\n"+
		"secrets:\n  - name: api-token\n  - name: other\n    env: OTHER_KEY\n")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Writes || !p.Scheduled() || p.Secrets[0].Env != "API_TOKEN" || p.Secrets[1].Env != "OTHER_KEY" || p.StopGrace != 5*time.Second {
		t.Fatalf("%+v", p)
	}
	keys := []string{}
	for _, s := range p.Settings("routines.backup.") {
		keys = append(keys, s.Key)
	}
	if got := strings.Join(keys, " "); got != "routines.backup.enabled routines.backup.schedule routines.backup.staleness routines.backup.timeout routines.backup.each-run routines.backup.catch-up-window" {
		t.Fatalf("settings: %s", got)
	}
	for _, bad := range []string{
		"executable: ./prog\n",
		"executable: ./prog\nwrites: false\nschedule: every day\n",
		"executable: ./prog\nwrites: false\npermissions: [keyboard]\n",
		"executable: ./prog\nwrites: false\nstop-grace: 11m\n",
	} {
		if _, err := Parse("backup", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestAddCopies(t *testing.T) {
	store := filepath.Join(t.TempDir(), "programs")
	desc := source(t, "executable: ./prog\nwrites: false\n", "echo original\n")
	p, err := In(store).Add("hello", desc, false)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p.Executable) != filepath.Join(store, "hello") {
		t.Fatalf("runs %s, not its copy", p.Executable)
	}
	before, _ := Checksum(p.Executable)
	script(t, filepath.Dir(desc), "prog", "echo swapped\n")
	if after, _ := Checksum(p.Executable); after != before {
		t.Fatal("the copy changed with the original")
	}
	if _, err := In(store).Add("hello", desc, false); err == nil {
		t.Fatal("added over an existing program")
	}
	if _, err := In(store).Add("other", desc, true); err == nil {
		t.Fatal("updated a program that doesn't exist")
	}
	if p, err = In(store).Add("hello", desc, true); err != nil {
		t.Fatal(err)
	}
	if after, _ := Checksum(p.Executable); after == before {
		t.Fatal("an update didn't copy the new executable")
	}
	set, err := In(store).Load()
	if err != nil || len(set.Items) != 1 || len(set.Errors) != 0 {
		t.Fatalf("%+v %v", set, err)
	}
	if _, err := In(store).Delete("hello"); err != nil || In(store).Exists("hello") {
		t.Fatalf("delete: %v", err)
	}
}

func TestAddRefusesWhatCantRun(t *testing.T) {
	store := t.TempDir()
	desc := source(t, "executable: ./prog\nwrites: false\n", "true\n")
	_ = os.Chmod(filepath.Join(filepath.Dir(desc), "prog"), 0o644)
	if _, err := In(store).Add("x", desc, false); err == nil || !strings.Contains(err.Error(), "chmod") {
		t.Fatalf("added a file that can't run: %v", err)
	}
	missing := source(t, "executable: ./nothing\nwrites: false\n", "true\n")
	if _, err := In(store).Add("x", missing, false); err == nil {
		t.Fatal("added a missing executable")
	}
	if In(store).Exists("x") {
		t.Fatal("a failed add left a program behind")
	}
}

func run(ctx context.Context, t *testing.T, body string, args ...string) (*Execution, string, error) {
	t.Helper()
	dir := t.TempDir()
	exe := script(t, dir, "prog", body)
	var log bytes.Buffer
	res, err := Exec(ctx, Invocation{Executable: exe, Args: args, Dir: dir, Env: Environment(dir, map[string]string{"GREETING": "hi"}), Log: &log})
	return res, log.String(), err
}

func TestExecCapsOutput(t *testing.T) {
	res, log, err := run(context.Background(), t, "echo first; i=0; while [ $i -lt 3000 ]; do echo 'a line of output that takes some room'; i=$((i+1)); done; echo 'the error at the end'; exit 1\n")
	if err == nil || !strings.Contains(err.Error(), "the error at the end") {
		t.Fatalf("the failure's reason should be the output's last line: %v", err)
	}
	if !res.OutputTruncated || len(res.Output) > OutputCap+100 || len(log) > OutputCap+200 {
		t.Fatalf("kept %d, logged %d, truncated %v", len(res.Output), len(log), res.OutputTruncated)
	}
	for name, s := range map[string]string{"kept": res.Output, "logged": log} {
		if !strings.HasPrefix(s, "first\n") || !strings.Contains(s, "KiB of output left out") || !strings.HasSuffix(s, "the error at the end\n") {
			t.Errorf("%s output should keep its start and its end, with the gap marked", name)
		}
	}
	res, _, err = run(context.Background(), t, "echo short\n")
	if err != nil || res.Output != "short\n" || res.OutputTruncated {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestAStoppedProgramGetsItsStopGraceToEndCleanly(t *testing.T) {
	for _, c := range []struct {
		grace time.Duration
		clean bool
	}{{50 * time.Millisecond, false}, {5 * time.Second, true}} {
		dir := t.TempDir()
		ready := filepath.Join(dir, "ready")
		exe := script(t, dir, "prog", "trap 'sleep 0.3; echo cleaned up; exit 3' TERM\ntouch '"+ready+"'\nwhile :; do sleep 0.05; done\n")
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			for _, err := os.Stat(ready); err != nil; _, err = os.Stat(ready) {
				time.Sleep(5 * time.Millisecond)
			}
			cancel()
		}()
		res, err := Exec(ctx, Invocation{Executable: exe, Dir: dir, Env: Environment(dir, nil), StopGrace: c.grace})
		if err == nil || (res.ExitCode == 3 && strings.Contains(res.Output, "cleaned up")) != c.clean {
			t.Errorf("a %s grace: %v, exit %d, %q", c.grace, err, res.ExitCode, res.Output)
		}
	}
}

func TestEnvironmentPassesTheDisplay(t *testing.T) {
	t.Setenv("DISPLAY", ":7")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("ANTHROPIC_API_KEY", "not for programs")
	env := strings.Join(Environment("/home/me", map[string]string{"TOKEN": "t"}), "\n")
	for _, want := range []string{"DISPLAY=:7", "HOME=/home/me", "TOKEN=t", "PATH=" + DefaultPath} {
		if !strings.Contains(env, want) {
			t.Errorf("lacks %s:\n%s", want, env)
		}
	}
	for _, not := range []string{"ANTHROPIC_API_KEY", "WAYLAND_DISPLAY="} {
		if strings.Contains(env, not) {
			t.Errorf("has %s:\n%s", not, env)
		}
	}
}

func TestAProgramKeepsTheLocksItIsGivenUntilItEnds(t *testing.T) {
	dir := t.TempDir()
	lock, gate := filepath.Join(dir, "x.lock"), filepath.Join(dir, "go")
	f, err := filelock.Take(lock, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	held := int(f.Fd())
	exe := script(t, dir, "prog", "while [ ! -e '"+gate+"' ]; do sleep 0.01; done\n")
	done := make(chan error, 1)
	go func() {
		_, err := Exec(context.Background(), Invocation{Executable: exe, Dir: dir, Env: Environment(dir, nil), Inherit: []*os.File{f}})
		done <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if out, err := exec.Command("pgrep", "-f", exe).Output(); err == nil && len(out) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the program never started")
		}
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Dup2(int(null.Fd()), held); err != nil {
		t.Fatal(err)
	}
	_ = null.Close()
	if _, err := filelock.Take(lock, true); !errors.Is(err, filelock.ErrHeld) {
		t.Fatalf("the lock went with the process that took it: %v", err)
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	again, err := filelock.Take(lock, false)
	if err != nil {
		t.Fatalf("the lock outlived the program: %v", err)
	}
	filelock.Drop(again)
}
