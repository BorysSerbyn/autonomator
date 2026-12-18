package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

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

const followEnv = "AUTONO_TEST_FOLLOW"

type followed struct{ Args, Env []string }

func useTransport(t *testing.T, env []string, args ...string) {
	t.Helper()
	exe := ok(os.Executable())(t)
	swap(t, &engine.RemoteTransport, func(config.RemoteCore, bool) serve.Transport {
		return serve.Command{Path: exe, Args: args, Env: env}
	})
	b, _ := json.Marshal(followed{Args: args, Env: env})
	t.Setenv(followEnv, string(b))
}

func followForTests() {
	var f followed
	if json.Unmarshal([]byte(os.Getenv(followEnv)), &f) != nil {
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	exe, _ := os.Executable()
	engine.RemoteTransport = func(config.RemoteCore, bool) serve.Transport {
		return serve.Command{Path: exe, Args: f.Args, Env: f.Env}
	}
	ctx, _ := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	_ = engine.Follow(ctx, os.Stdout, os.Args[2], os.Args[3], true)
	os.Exit(0)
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
	if added.State != "connected" || added.AuthorizedKeys != want {
		t.Fatalf("%+v", added)
	}
	cliFails(t, cfg, "already a remote", "remotes", "add", "homelab", "me@elsewhere")
	cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "homelab", "me@elsewhere", "--replace")
	if r := cliJSON[[]runstatus.Remote](t, cfg, "remotes", "list"); len(r) != 1 || r[0].Destination != "me@elsewhere" || r[0].State != "unknown" {
		t.Fatalf("re-added: %+v", r)
	}
	enginetest.Daemon(t, there.Layout.Config())
	if check := cliJSON[engine.RemotesCheck](t, cfg, "remotes", "check"); check.Remotes[0].State != "connected" || check.Remotes[0].Problem != "" || !strings.HasPrefix(check.Remotes[0].StateText, "connected · ") {
		t.Fatalf("%+v", check)
	}
	mustCLI(t, cfg, "remotes", "remove", "homelab")
}
