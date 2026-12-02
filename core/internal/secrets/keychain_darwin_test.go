package secrets

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// Touches the real login Keychain; opt in with AUTONO_KEYCHAIN_TEST=1.
func TestKeychainRoundTrip(t *testing.T) {
	if os.Getenv("AUTONO_KEYCHAIN_TEST") == "" {
		t.Skip("set AUTONO_KEYCHAIN_TEST=1 to run")
	}
	k := Keychain{Service: "dev.autono.test"}
	key := "roundtrip"
	val := `{"json":"with \"quotes\" and\nnewlines"}`
	t.Cleanup(func() { _ = k.Delete(key) })

	if err := k.Set(key, val); err != nil {
		t.Fatal(err)
	}
	got, err := k.Get(key)
	if err != nil || got != val {
		t.Fatalf("Get = %q, %v; want %q", got, err, val)
	}
	if err := k.Delete(key); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Get(key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: err = %v, want ErrNotFound", err)
	}
}

// Keys reads security's dump: generic passwords of the service only, their
// accounts quoted or in hex.
func TestDumpedKeys(t *testing.T) {
	dump := `keychain: "/Users/me/Library/Keychains/login.keychain-db"
version: 512
class: "genp"
attributes:
    0x00000007 <blob>="dev.old: anthropic"
    0x00000008 <blob>=<NULL>
    "acct"<blob>="anthropic"
    "cdat"<timedate>=0x32303236313230323130303030305A00  "20261202100000Z\000"
    "svce"<blob>="dev.old"
keychain: "/Users/me/Library/Keychains/login.keychain-db"
version: 512
class: "genp"
attributes:
    "acct"<blob>=0x6E6F7465732E6F61757468  "notes.oauth"
    "svce"<blob>="dev.old"
keychain: "/Users/me/Library/Keychains/login.keychain-db"
version: 512
class: "genp"
attributes:
    "acct"<blob>="theirs"
    "svce"<blob>="dev.other"
keychain: "/Users/me/Library/Keychains/login.keychain-db"
version: 512
class: "inet"
attributes:
    "acct"<blob>="web"
    "svce"<blob>="dev.old"
`
	if got := strings.Join(dumpedKeys(dump, "dev.old"), ","); got != "anthropic,notes.oauth" {
		t.Fatalf("dumpedKeys = %s", got)
	}
	if got := dumpedKeys("", "dev.old"); len(got) != 0 {
		t.Fatalf("empty dump: %v", got)
	}
}
