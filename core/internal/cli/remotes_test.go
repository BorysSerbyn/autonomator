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
)

const foreignEnv = "AUTONO_TEST_FOREIGN_SERVE"

func serveForeignHello() {
	b, _ := json.Marshal(remote.Message{Type: "hello", Hello: &remote.Hello{App: "Other", BundleID: "com.example.other", Version: "9.0.0", Protocol: remote.Protocol}})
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
	useTransport(t, []string{foreignEnv + "=1"})
	if out, err := cli(t, cfg, "remotes", "add", "homelab", "me@homelab"); err == nil || !strings.Contains(out, "it runs Other 9.0.0") {
		t.Fatalf("another app: %v %s", err, out)
	}
	if rows := cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list"); len(rows) != 0 {
		t.Fatalf("saved a remote that failed its check: %+v", rows)
	}

	useTransport(t, []string{cliEnv + "=1"}, "--config", there.Layout.Config(), "serve")
	added := cliJSON[engine.RemoteAdded](t, cfg, "remotes", "add", "homelab", "me@homelab")
	if added.State != "connected" || added.Version == "" || added.AuthorizedKeys != `restrict,command="`+exe+` serve"` {
		t.Fatalf("%+v", added)
	}
	if out, err := cli(t, cfg, "remotes", "add", "homelab", "me@other"); err == nil || !strings.Contains(out, "already a remote") {
		t.Fatalf("added twice: %v %s", err, out)
	}
	rows := cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list")
	if len(rows) != 1 || rows[0].Name != "homelab" || rows[0].Destination != "me@homelab" || rows[0].Command != product.Command || rows[0].State != "unknown" {
		t.Fatalf("%+v", rows)
	}
	seen := time.Now().Add(-time.Minute).Truncate(time.Second)
	if err := atomicfile.WriteJSON(here.Layout.RemoteCache("homelab"), engine.RemoteCache{State: runstatus.RemoteUnreachable, Since: seen, LastSeen: &seen, Version: "6.0.0", Problem: "no word"}); err != nil {
		t.Fatal(err)
	}
	rows = cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list")
	if r := rows[0]; r.State != "unreachable" || r.Version != "6.0.0" || r.Since == nil || !r.Since.Equal(seen) || r.Problem != "no word" {
		t.Fatalf("%+v", r)
	}
	check := cliJSON[RemotesCheckOutput](t, cfg, "remotes", "check")
	if len(check.Remotes) != 1 || check.Remotes[0].State != "connected" {
		t.Fatalf("%+v", check)
	}

	if out, err := cli(t, cfg, "remotes", "remove", "homelab"); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := os.Stat(here.Layout.RemoteCache("homelab")); !os.IsNotExist(err) {
		t.Fatalf("the cache is still there: %v", err)
	}
	if rows := cliJSON[[]engine.RemoteInfo](t, cfg, "remotes", "list"); len(rows) != 0 {
		t.Fatalf("%+v", rows)
	}
	if _, err := cli(t, cfg, "remotes", "remove", "homelab"); err == nil {
		t.Fatal("removed a remote twice")
	}
}
