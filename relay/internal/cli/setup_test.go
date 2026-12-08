package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/relay/internal/auth"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/sshkey"
)

func TestMain(m *testing.M) {
	auth.Cost = auth.Argon2{Time: 1, Memory: 8, Threads: 1}
	os.Exit(m.Run())
}

func TestSetup(t *testing.T) {
	r := newRun(t)
	r.serves["me@homelab"] = fakeserve.New()
	r.app.Stdin = strings.NewReader("nowhere\n0.0.0.0:8470\n\nshort\ncorrect horse battery\ncorrect horse batterie\ncorrect horse battery\ncorrect horse battery\n" +
		"homelab\nme@homelab\n\npi\npi\n/opt/autono\n\n")
	code, out := r.do("setup")
	if code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	public, _ := sshkey.Public(r.app.Paths.Key())
	for _, want := range []string{"The relay's SSH key: " + public, "That isn't an address", "beyond this machine: without HTTPS in front of it",
		"The admin's name [admin]: ", "It has 5 characters: it needs at least 12.", "They differ", "Added homelab", "pi wasn't added", "Set up"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	cfg, _ := config.Load(r.app.Paths.File())
	if cfg.Listen != "0.0.0.0:8470" || len(cfg.Remotes) != 1 {
		t.Fatalf("%+v", cfg)
	}
	users, _ := auth.LoadUsers(r.app.Paths.Users())
	if u, ok := users.SignIn("admin", "correct horse battery"); !ok || u.Role != auth.Admin {
		t.Fatal("no admin")
	}

	r.app.Stdin, r.app.in = strings.NewReader("127.0.0.1:8470\n"), nil
	if code, out := r.do("setup"); code != 0 || !strings.Contains(out, "The admin is admin: `autono-relay password` changes the password.") ||
		strings.Contains(out, "Warning") {
		t.Fatalf("again: %d %s", code, out)
	}
}

func TestPassword(t *testing.T) {
	r := newRun(t)
	if code, out := r.do("password"); code != 1 || !strings.Contains(out, "run `autono-relay setup`") {
		t.Fatalf("%d %s", code, out)
	}
	var u auth.Users
	_ = u.SetPassword("me", auth.Admin, "correct horse battery")
	_ = u.Save(r.app.Paths.Users())
	r.app.Stdin = strings.NewReader("another horse battery\nanother horse battery\n")
	if code, out := r.do("password"); code != 0 || !strings.Contains(out, "Changed me's password: every session has ended.") {
		t.Fatalf("%d %s", code, out)
	}
	users, _ := auth.LoadUsers(r.app.Paths.Users())
	if _, ok := users.SignIn("me", "another horse battery"); !ok {
		t.Fatal("unchanged")
	}
}
