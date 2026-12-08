package sshkey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestTheKeyIsMadeOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "id_ed25519")
	pub, err := Ensure(path)
	if err != nil || !strings.HasPrefix(pub, "ssh-ed25519 ") || !strings.HasSuffix(pub, " autono-relay") {
		t.Fatalf("%q %v", pub, err)
	}
	b, _ := os.ReadFile(path)
	if _, err := ssh.ParsePrivateKey(b); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	if again, err := Ensure(path); err != nil || again != pub {
		t.Fatalf("made again: %q %v", again, err)
	}
}

func TestTheAuthorizedKeysLineForcesReadOnly(t *testing.T) {
	for command, want := range map[string]string{
		"autono":            `restrict,command="autono serve --read-only" ssh-ed25519 AAAA autono-relay`,
		"/opt/my apps/auto": `restrict,command="'/opt/my apps/auto' serve --read-only" ssh-ed25519 AAAA autono-relay`,
		`a"b`:               `restrict,command="'a\"b' serve --read-only" ssh-ed25519 AAAA autono-relay`,
	} {
		if got := AuthorizedKeysLine(command, "ssh-ed25519 AAAA autono-relay"); got != want {
			t.Errorf("%s: %s", command, got)
		}
	}
}
