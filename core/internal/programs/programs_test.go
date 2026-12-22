//go:build unix

package programs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func run(ctx context.Context, t *testing.T, body string, args ...string) (*Execution, string, error) {
	t.Helper()
	dir := t.TempDir()
	exe := script(t, dir, "prog", body)
	var log bytes.Buffer
	res, err := Exec(ctx, Invocation{Executable: exe, Checksum: checksum(t, exe), Args: args, Dir: dir, Env: Environment(dir, "", map[string]string{"GREETING": "hi"}), Log: &log})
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
		res, err := Exec(ctx, Invocation{Executable: exe, Checksum: checksum(t, exe), Dir: dir, Env: Environment(dir, "", nil), StopGrace: c.grace})
		if err == nil || (res.ExitCode == 3 && strings.Contains(res.Output, "cleaned up")) != c.clean {
			t.Errorf("a %s grace: %v, exit %d, %q", c.grace, err, res.ExitCode, res.Output)
		}
	}
}

func TestEnvironmentPassesTheDisplay(t *testing.T) {
	t.Setenv("DISPLAY", ":7")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("ANTHROPIC_API_KEY", "not for programs")
	env := strings.Join(Environment("/home/me", "/home/me/config.yaml", map[string]string{"TOKEN": "t"}), "\n")
	for _, want := range []string{"DISPLAY=:7", "HOME=/home/me", "TOKEN=t", "PATH=" + DefaultPath, ConfigEnv + "=/home/me/config.yaml"} {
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

func checksum(t *testing.T, path string) string {
	t.Helper()
	sum, err := Checksum(path)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}
