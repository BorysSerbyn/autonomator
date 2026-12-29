package cli

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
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
	swap(t, &engine.RemoteTransport, func(remote.Address, bool) serve.Transport {
		return serve.Command{Path: exe, Args: args, Env: env}
	})
}

type silentRemote struct{}

func (silentRemote) Dial() (io.ReadWriteCloser, error) {
	here, _ := net.Pipe()
	return here, nil
}

func TestRemotes(t *testing.T) {
	there := enginetest.Fixture(t, nil, nil)
	here := enginetest.Fixture(t, nil, nil)
	cfg := here.Layout.Config()
	exe, _ := os.Executable()
	enginetest.Daemon(t, cfg)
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
	if list := cliJSON[views.RemotesView](t, cfg, "remotes", "list"); len(list.Remotes) != 0 || list.Count != "None" {
		t.Fatalf("saved a remote that failed its check: %+v", list)
	}
	useTransport(t, []string{cliEnv + "=1"}, "--config", there.Layout.Config(), "serve")
	added := cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "homelab", "me@homelab")
	want := `restrict,command="` + strings.ReplaceAll(serve.ShellWord(exe)+" serve", `"`, `\"`) + `"`
	if added.State != "connected" || added.AuthorizedKeys != want {
		t.Fatalf("%+v", added)
	}
	cliFails(t, cfg, "already a remote", "remotes", "add", "homelab", "me@elsewhere")
	cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "homelab", "me@elsewhere", "--replace")
	if r := cliJSON[views.RemotesView](t, cfg, "remotes", "list"); r.Count != "1 remote" || len(r.Remotes) != 1 || r.Remotes[0].Destination != "me@elsewhere" {
		t.Fatalf("re-added: %+v", r)
	}
	enginetest.Daemon(t, there.Layout.Config())
	if check := cliJSON[views.RemotesView](t, cfg, "remotes", "check"); check.Remotes[0].State != "connected" || len(check.Remotes[0].Problems) != 1 || !strings.HasPrefix(check.Remotes[0].Problems[0].Text, "homelab: the plan's usage can't be read") || !strings.HasPrefix(check.Remotes[0].StateText, "connected · ") {
		t.Fatalf("%+v", check)
	}
	useTransport(t, []string{foreignEnv + "=windows"})
	if out, err := cli(t, cfg, "remotes", "check"); err == nil || !strings.Contains(out, "can't reach homelab (since ") || !strings.Contains(out, "fix: ") {
		t.Fatalf("one that can't be used: %v\n%s", err, out)
	}
	mustCLI(t, cfg, "remotes", "remove", "homelab")
}
