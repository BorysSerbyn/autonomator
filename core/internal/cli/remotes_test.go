package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const foreignEnv = "AUTONO_TEST_FOREIGN_SERVE"

func serveForeignHello() {
	h := remote.Hello{App: "Oth\x1ber\x07", BundleID: "com.example.other", Version: "9.0.0", Protocol: remote.Protocol}
	if os.Getenv(foreignEnv) == "windows" {
		h = remote.Hello{App: product.Name, BundleID: product.BundleID(), Version: product.Version, Protocol: remote.Protocol, OS: "windows"}
	}
	b, _ := json.Marshal(remote.Message{Type: "hello", Hello: &h})
	_, _ = os.Stdout.Write(append(b, '\n'))
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func useTransport(t *testing.T, env []string, args ...string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	was := engine.RemoteTransport
	engine.RemoteTransport = func(config.RemoteCore) remote.Transport {
		return remote.Command{Path: exe, Args: args, Env: env}
	}
	t.Cleanup(func() { engine.RemoteTransport = was })
}

func TestRemotes(t *testing.T) {
	there, _ := enginetest.Fixture(t, nil, nil)
	here, _ := enginetest.Fixture(t, nil, nil)
	cfg := here.Layout.Config()
	exe, _ := os.Executable()

	if rows := cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list"); len(rows) != 0 {
		t.Fatalf("%+v", rows)
	}
	out, err := cli(t, cfg, "remotes", "add", "homelab", "me@nowhere")
	if err == nil || !strings.Contains(out, "run `ssh me@nowhere` yourself") || !strings.Contains(out, "--command ~/.local/bin/") {
		t.Fatalf("unreachable: %v %s", err, out)
	}
	useTransport(t, []string{foreignEnv + "=other"})
	if out, err := cli(t, cfg, "remotes", "add", "homelab", "me@homelab"); err == nil || !strings.Contains(out, "it runs Other 9.0.0") || strings.Contains(out, "\x1b") {
		t.Fatalf("another app: %v %q", err, out)
	}
	useTransport(t, []string{foreignEnv + "=windows"})
	if out, err := cli(t, cfg, "remotes", "add", "homelab", "me@homelab"); err == nil || !strings.Contains(out, "Windows") {
		t.Fatalf("a Windows core: %v %s", err, out)
	}
	if rows := cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list"); len(rows) != 0 {
		t.Fatalf("saved a remote that failed its check: %+v", rows)
	}

	useTransport(t, []string{cliEnv + "=1"}, "--config", there.Layout.Config(), "serve")
	added := cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "homelab", "me@homelab")
	served := exe
	if !strings.HasPrefix(exe, "/") {
		served = product.Command
	}
	want := `restrict,command="` + strings.ReplaceAll(remote.ShellWord(served)+" serve", `"`, `\"`) + `"`
	if added.State != "connected" || added.Version == "" || added.AuthorizedKeys != want || !strings.Contains(added.Problem, "scheduler isn't running") {
		t.Fatalf("%+v", added)
	}
	cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "nas", "me@nas")
	rows := cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list")
	if len(rows) != 2 || rows[0].Name != "homelab" || rows[0].Destination != "me@homelab" || rows[0].Command != product.Command || rows[0].State != "unknown" {
		t.Fatalf("%+v", rows)
	}
	seen := time.Now().Add(-time.Minute).Truncate(time.Second)
	cache := engine.RemoteCache{Remote: runstatus.Remote{Name: "homelab", State: runstatus.RemoteUnreachable, Since: seen, LastSeen: &seen, Problem: "no word"},
		Hello: &remote.Hello{Version: "6.0.0"}}
	if err := atomicfile.WriteJSON(here.Layout.RemoteCache("homelab"), cache); err != nil {
		t.Fatal(err)
	}
	if out, err := cli(t, cfg, "remotes", "add", "homelab", "me@elsewhere"); err == nil || !strings.Contains(out, "already a remote") {
		t.Fatalf("replaced without --replace: %v %s", err, out)
	}
	cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "homelab", "me@elsewhere", "--replace")
	rows = cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list")
	if r := rows[0]; r.Destination != "me@elsewhere" || r.State != "unreachable" || r.Version != "6.0.0" || r.Since == nil || !r.Since.Equal(seen) || r.Problem != "no word" {
		t.Fatalf("re-added, or its cache: %+v", r)
	}
	if out, err := cli(t, cfg, "remotes", "check", "homelab"); err == nil || !strings.Contains(out, "scheduler isn't running") {
		t.Fatalf("a dead scheduler checked fine: %v %s", err, out)
	}
	if err := runstatus.Heartbeat(there.Layout.RunStatus(), time.Now(), time.Minute); err != nil {
		t.Fatal(err)
	}
	check := cliJSON[engine.RemotesCheck](t, cfg, "remotes", "check")
	if len(check.Remotes) != 2 || check.Remotes[0].State != "connected" || check.Remotes[0].Problem != "" {
		t.Fatalf("%+v", check)
	}

	if out, err := cli(t, cfg, "remotes", "remove", "homelab"); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if rows := cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list"); len(rows) != 1 || rows[0].Name != "nas" {
		t.Fatalf("%+v", rows)
	}
	if _, err := cli(t, cfg, "remotes", "remove", "homelab"); err == nil {
		t.Fatal("removed a remote twice")
	}
}

func TestInvokedAs(t *testing.T) {
	dir := t.TempDir()
	name := "pt-cmd"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if got := invokedAs("pt-cmd", "/real/exe"); got != filepath.Join(dir, name) {
		t.Errorf("on the PATH: %s", got)
	}
	t.Chdir(dir)
	if got := invokedAs("./"+name, "/real/exe"); !filepath.IsAbs(got) || filepath.Base(got) != name {
		t.Errorf("relative: %s", got)
	}
	if got := invokedAs("pt-no-such-command", "/real/exe"); got != "/real/exe" {
		t.Errorf("fallback: %s", got)
	}
}

func TestDoctorRemotes(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	for _, name := range []string{"homelab", "nas", "pi"} {
		if err := config.SetRemote(cfg, name, config.RemoteCore{Destination: "me@" + name, Command: product.Command}); err != nil {
			t.Fatal(err)
		}
	}
	if err := atomicfile.Write(a.Layout.SSHAgentProblem(), []byte("no agent")); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := runstatus.SetRemotes(a.Layout.RunStatus(), []runstatus.Remote{
		{Name: "homelab", State: runstatus.RemoteUnreachable, Since: now, Problem: "timed out"},
		{Name: "nas", State: runstatus.RemoteConnected, Since: now},
		{Name: "pi", State: runstatus.RemoteConnected, Since: now, SchedulerAlive: true, Health: runstatus.HealthOK},
	}, now); err != nil {
		t.Fatal(err)
	}
	out, _ := cli(t, cfg, "doctor", "--json")
	for _, want := range []string{`"area": "remote"`, "can't be reached: timed out", "no agent; run `ssh me@homelab` yourself", "its scheduler isn't running"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, `"subject": "pi"`) {
		t.Errorf("a remote that's up was reported:\n%s", out)
	}
	if out, _ := cli(t, cfg, "remotes", "check", "pi", "--json"); !strings.Contains(out, `"agentProblem": "no agent"`) {
		t.Errorf("not the scheduler's agent problem:\n%s", out)
	}
}
