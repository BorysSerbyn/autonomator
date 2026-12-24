package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/sshkey"
)

type run struct {
	app            *App
	serves         map[string]*fakeserve.Serve
	stdout, stderr bytes.Buffer
}

func newRun(t *testing.T) *run {
	r := &run{serves: map[string]*fakeserve.Serve{}}
	r.app = &App{Stdin: strings.NewReader(""), Stdout: &r.stdout, Stderr: &r.stderr, Version: "6.2.0",
		Paths: config.Paths{Config: t.TempDir(), State: t.TempDir()},
		Transport: func(_ config.Paths, rm config.Remote) serve.Transport {
			s, ok := r.serves[rm.Destination]
			if !ok {
				s = fakeserve.New()
				s.Unreachable = errors.New("exit status 255: Permission denied (publickey)")
			}
			return s
		}}
	return r
}

func (r *run) do(args ...string) (int, string) {
	r.stdout.Reset()
	r.stderr.Reset()
	code := r.app.Run(context.Background(), args)
	return code, r.stdout.String() + r.stderr.String()
}

func TestRemotes(t *testing.T) {
	r := newRun(t)
	r.serves["me@homelab"] = fakeserve.New()
	full := fakeserve.New()
	full.Hello.ReadOnlyKey = false
	r.serves["nas"] = full
	plain := fakeserve.New()
	plain.Plain = true
	r.serves["me@box"] = plain

	if code, out := r.do("remotes", "add", "homelab", "me@homelab"); code != 0 || !strings.Contains(out, "Added homelab: Autonomator 6.1.0 on linux, read-only") {
		t.Fatalf("%d %s", code, out)
	}
	public, _ := sshkey.Public(r.app.Paths.Key())
	code, out := r.do("remotes", "add", "nas", "nas", "--command", "/opt/autono")
	if code != 1 || !strings.Contains(out, `restrict,command="/opt/autono serve --read-only" `+public) || !strings.Contains(out, "nas wasn't added: its key for the relay isn't restricted to `serve --read-only`") {
		t.Fatalf("%d %s", code, out)
	}
	code, out = r.do("remotes", "add", "box", "me@box", "--command", "~/.local/bin/autono")
	if code != 1 || !strings.Contains(out, `restrict,command="~/.local/bin/autono serve --read-only" `+public) || !strings.Contains(out, "box wasn't added: its key for the relay isn't restricted to `serve --read-only`") {
		t.Fatalf("a plain key: %d %s", code, out)
	}
	if code, out := r.do("remotes", "add", "pi", "pi"); code != 1 || !strings.Contains(out, "Permission denied (publickey)") ||
		!strings.Contains(out, "(`autono-relay key` prints") {
		t.Fatalf("%d %s", code, out)
	}
	if code, out := r.do("remotes", "add", "pi", "pi", "--command", "~/.local/bin/autono"); code != 1 || !strings.Contains(out, "`autono-relay key --command ~/.local/bin/autono`") {
		t.Fatalf("%d %s", code, out)
	}
	if code, _ := r.do("remotes", "add", "homelab", "me@homelab"); code != 1 {
		t.Fatal("added twice")
	}
	if code, _ := r.do("remotes", "add", "../x", "me@homelab"); code != 1 {
		t.Fatal("added a bad name")
	}
	cfg, _ := config.Load(r.app.Paths.File())
	if len(cfg.Remotes) != 1 || cfg.Remotes["homelab"] != (config.Remote{Destination: "me@homelab", Command: "autono"}) {
		t.Fatalf("%+v", cfg)
	}

	if code, out := r.do("remotes", "list"); code != 0 || !strings.Contains(out, "homelab  me@homelab   autono   -      never") {
		t.Fatalf("%d %q", code, out)
	}
	if code, out := r.do("remotes", "check"); code != 0 || out != "homelab: Autonomator 6.1.0 on linux, read-only\n" {
		t.Fatalf("%d %q", code, out)
	}
	r.serves["me@homelab"].Set(func(s *fakeserve.Serve) { s.Hello.Protocol = 2 })
	if code, out := r.do("remotes", "check", "homelab"); code != 1 || !strings.Contains(out, "serve protocol 2") {
		t.Fatalf("%d %q", code, out)
	}
	_ = os.MkdirAll(r.app.Paths.State+"/cores", 0o700)
	_ = os.WriteFile(r.app.Paths.Kept("homelab"), []byte(`{"name":"homelab","state":"connected"}`), 0o600)
	if code, out := r.do("remotes", "remove", "homelab"); code != 0 || !strings.Contains(out, "Removed homelab") {
		t.Fatalf("%d %q", code, out)
	}
	if _, err := os.Stat(r.app.Paths.Kept("homelab")); !os.IsNotExist(err) {
		t.Error("kept state left behind")
	}
	if code, out := r.do("remotes", "list"); code != 0 || !strings.Contains(out, "No cores") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestKeyAndVersion(t *testing.T) {
	r := newRun(t)
	code, out := r.do("key", "--command", "~/.local/bin/autono")
	public, _ := sshkey.Public(r.app.Paths.Key())
	if code != 0 || public == "" || out != public+"\n\nOn each core, in ~/.ssh/authorized_keys:\nrestrict,command=\"~/.local/bin/autono serve --read-only\" "+public+"\n" {
		t.Fatalf("%d %q", code, out)
	}
	if code, out := r.do("version"); code != 0 || out != "6.2.0\n" {
		t.Fatalf("%d %q", code, out)
	}
	if code, out := r.do("remotes", "remove"); code != 2 || !strings.Contains(out, "Usage: autono-relay remotes remove <name>") {
		t.Fatalf("%d %q", code, out)
	}
	if code, out := r.do("nothing"); code != 2 || !strings.Contains(out, "remotes add") {
		t.Fatalf("%d %q", code, out)
	}
}
