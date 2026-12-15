package cli

import (
	"encoding/json"
	"io"
	"os"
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
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const foreignEnv = "AUTONO_TEST_FOREIGN_SERVE"

func serveForeignHello() {
	h := serve.Hello{App: "Oth\x1ber\x07", BundleID: "com.example.other", Version: "9.0.0", Protocol: serve.Protocol}
	if os.Getenv(foreignEnv) == "windows" {
		h = serve.Hello{App: product.Name, BundleID: product.BundleID(), Version: product.Version, Protocol: serve.Protocol, OS: "windows"}
	}
	b, _ := json.Marshal(remote.Message{Type: "hello", Hello: &h})
	_, _ = os.Stdout.Write(append(b, '\n'))
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func useTransport(t *testing.T, env []string, args ...string) {
	t.Helper()
	exe := ok(os.Executable())(t)
	swap(t, &engine.RemoteTransport, func(config.RemoteCore, bool) serve.Transport {
		return serve.Command{Path: exe, Args: args, Env: env}
	})
}

func TestRemotes(t *testing.T) {
	there := enginetest.Fixture(t, nil, nil)
	here := enginetest.Fixture(t, nil, nil)
	cfg := here.Layout.Config()
	exe, _ := os.Executable()
	out, err := cli(t, cfg, "remotes", "add", "homelab", "me@nowhere")
	if err == nil || !strings.Contains(out, "run `ssh me@nowhere` yourself") {
		t.Fatalf("unreachable: %v %s", err, out)
	}
	useTransport(t, []string{foreignEnv + "=other"})
	mustCLI(t, cfg, "settings", "set", engine.OtherAppsSetting, "false")
	if out, err := cli(t, cfg, "remotes", "add", "homelab", "me@homelab"); err == nil || !strings.Contains(out, "it runs Other 9.0.0, another app") || strings.Contains(out, "\x1b") {
		t.Fatalf("another app: %v %q", err, out)
	}
	useTransport(t, []string{foreignEnv + "=windows"})
	cliFails(t, cfg, "Windows", "remotes", "add", "homelab", "me@homelab")
	if rows := cliJSON[[]runstatus.Remote](t, cfg, "remotes", "list"); len(rows) != 0 {
		t.Fatalf("saved a remote that failed its check: %+v", rows)
	}
	useTransport(t, []string{cliEnv + "=1"}, "--config", there.Layout.Config(), "serve")
	added := cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "homelab", "me@homelab")
	want := `restrict,command="` + strings.ReplaceAll(serve.ShellWord(exe)+" serve", `"`, `\"`) + `"`
	if added.State != "connected" || added.AuthorizedKeys != want || !strings.Contains(added.Problem, "scheduler isn't running") {
		t.Fatalf("%+v", added)
	}
	seen := time.Now().Add(-time.Minute).Truncate(time.Second)
	cache := engine.RemoteCache{Remote: runstatus.Remote{Name: "homelab", State: runstatus.RemoteUnreachable, Since: seen, Problem: "no word"}}
	must(t, atomicfile.WriteJSON(here.Layout.RemoteCache("homelab"), cache))
	cliFails(t, cfg, "already a remote", "remotes", "add", "homelab", "me@elsewhere")
	cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "homelab", "me@elsewhere", "--replace")
	if r := cliJSON[[]runstatus.Remote](t, cfg, "remotes", "list"); len(r) != 1 || r[0].Destination != "me@elsewhere" || r[0].State != "unreachable" || r[0].Problem != "no word" || !strings.HasPrefix(r[0].StateText, "unreachable · since ") {
		t.Fatalf("re-added, or its cache: %+v", r)
	}
	cliFails(t, cfg, "scheduler isn't running", "remotes", "check", "homelab")
	must(t, runstatus.Heartbeat(there.Layout.RunStatus(), time.Now(), time.Minute))
	if check := cliJSON[engine.RemotesCheck](t, cfg, "remotes", "check"); check.Remotes[0].State != "connected" || check.Remotes[0].Problem != "" || !strings.HasPrefix(check.Remotes[0].StateText, "connected · ") {
		t.Fatalf("%+v", check)
	}
	mustCLI(t, cfg, "remotes", "remove", "homelab")
}

func TestDoctorRemotes(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	for _, name := range []string{"homelab", "pi"} {
		must(t, config.SetRemote(cfg, name, config.RemoteCore{Destination: "me@" + name, Command: product.Command}))
	}
	must(t, atomicfile.Write(a.Layout.SSHAgentProblem(), []byte("no agent")))
	now := time.Now()
	if err := runstatus.SetRemotes(a.Layout.RunStatus(), []runstatus.Remote{
		{Name: "homelab", State: runstatus.RemoteUnreachable, Since: now, Problem: "timed out"},
		{Name: "pi", State: runstatus.RemoteConnected, Since: now, SchedulerAlive: true, Health: runstatus.HealthOK},
	}, now); err != nil {
		t.Fatal(err)
	}
	out, _ := cli(t, cfg, "doctor", "--json")
	if !strings.Contains(out, "homelab can't be reached (since ") || !strings.Contains(out, "): timed out") || !strings.Contains(out, "no agent; run `ssh me@homelab` yourself") || strings.Contains(out, `"subject": "pi"`) {
		t.Errorf("doctor:\n%s", out)
	}
}
