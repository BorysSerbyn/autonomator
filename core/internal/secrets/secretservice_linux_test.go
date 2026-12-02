package secrets

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// fakeSecretTool keeps items like secret-tool does, keyed by the attributes.
// Keys in locked are in a locked keyring: lookup finds nothing, as
// secret-tool's does when no prompt can unlock it; search still lists them.
func fakeSecretTool(t *testing.T) (items map[string]string, locked map[string]bool) {
	t.Helper()
	items, locked = map[string]string{}, map[string]bool{}
	orig, origSearch := secretTool, secretToolSearch
	t.Cleanup(func() { secretTool, secretToolSearch = orig, origSearch })
	secretToolSearch = func(args ...string) ([]byte, error) { return secretTool("", append([]string{"search"}, args...)...) }
	secretTool = func(stdin string, args ...string) ([]byte, error) {
		notFound := exec.Command("false").Run() // a bare non-zero exit
		switch args[0] {
		case "store":
			i := slices.Index(args, "service")
			items[args[i+1]+"/"+args[i+3]] = stdin
			return nil, nil
		case "lookup":
			v, ok := items[args[2]+"/"+args[4]]
			if !ok || locked[args[4]] {
				return nil, notFound
			}
			return []byte(v), nil
		case "search":
			if args[1] == "--all" { // search --all service <service>
				var out strings.Builder
				for k := range items {
					if svc, acct, _ := strings.Cut(k, "/"); svc == args[3] {
						out.WriteString("[/" + acct + "]\nlabel = x\nattribute.service = " + svc + "\nattribute.account = " + acct + "\n")
					}
				}
				if out.Len() == 0 {
					return nil, notFound
				}
				return []byte(out.String()), nil
			}
			if _, ok := items[args[2]+"/"+args[4]]; ok {
				return []byte("[/1]\nlabel = x\nattribute.account = " + args[4] + "\n"), nil
			}
			return nil, nil
		case "clear":
			k := args[2] + "/" + args[4]
			if _, ok := items[k]; !ok {
				return nil, notFound
			}
			delete(items, k)
			return nil, nil
		}
		t.Fatalf("unexpected secret-tool %v", args)
		return nil, nil
	}
	return items, locked
}

func TestSecretServiceRoundTrip(t *testing.T) {
	items, _ := fakeSecretTool(t)
	s := SecretService{Service: "test.autono"}
	if _, err := s.Get("k"); err != ErrNotFound {
		t.Fatalf("missing: %v", err)
	}
	value := "multi\nline \"quoted\" value"
	if err := s.Set("k", value); err != nil {
		t.Fatal(err)
	}
	if items["test.autono/k"] == value {
		t.Fatal("stored unencoded")
	}
	if got, err := s.Get("k"); err != nil || got != value {
		t.Fatalf("Get = %q, %v", got, err)
	}
	items["test.autono/by-hand"] = "plain\n"
	if got, _ := s.Get("by-hand"); got != "plain" {
		t.Fatalf("hand-stored value = %q", got)
	}
	if err := s.Delete("k"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("k"); err != nil {
		t.Fatalf("deleting a missing key: %v", err)
	}
}

// A secret in a locked keyring isn't "not found" (which would read as never
// signed in): it says the keyring is locked.
func TestSecretServiceLockedKeyring(t *testing.T) {
	_, locked := fakeSecretTool(t)
	s := SecretService{Service: "test.autono"}
	if err := s.Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	locked["k"] = true
	_, err := s.Get("k")
	if err == nil || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("Get from a locked keyring: %v", err)
	}
	if _, err := s.Get("missing"); err != ErrNotFound {
		t.Fatalf("a missing key while locked: %v", err)
	}
}

// Keys lists the service's accounts, locked ones too, and no other service's.
func TestSecretServiceKeys(t *testing.T) {
	items, locked := fakeSecretTool(t)
	old, other := SecretService{Service: "dev.old"}, SecretService{Service: "dev.other"}
	if keys, err := old.Keys(); err != nil || len(keys) != 0 {
		t.Fatalf("none: %v %v", keys, err)
	}
	for _, k := range []string{"b", "a"} {
		if err := old.Set(k, "v-"+k); err != nil {
			t.Fatal(err)
		}
	}
	_ = other.Set("c", "v")
	locked["b"] = true
	keys, err := old.Keys()
	if err != nil || strings.Join(keys, ",") != "a,b" {
		t.Fatalf("Keys = %v, %v (items %v)", keys, err, items)
	}
}

// The real secret-tool, in a running and unlocked keyring: secrets move
// from one service to another. Opt in with AUTONO_SECRET_SERVICE_TEST=1
// (it writes to the keyring; a throwaway one, in a container, say).
func TestSecretServiceMoveReal(t *testing.T) {
	if os.Getenv("AUTONO_SECRET_SERVICE_TEST") == "" {
		t.Skip("set AUTONO_SECRET_SERVICE_TEST=1 to run (it writes to the keyring)")
	}
	from, to := SecretService{Service: "dev.autono.test.from"}, SecretService{Service: "dev.autono.test.to"}
	vals := map[string]string{"anthropic": "sk-1", "notes.oauth": `{"token":"t","multi":"line\nvalue"}`}
	for k, v := range vals {
		if err := from.Set(k, v); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = from.Delete(k); _ = to.Delete(k) })
	}
	if keys, err := from.Keys(); err != nil || strings.Join(keys, ",") != "anthropic,notes.oauth" {
		t.Fatalf("Keys = %v, %v", keys, err)
	}
	res, err := Move(from, to)
	if err != nil || len(res.Moved) != 2 || len(res.Left) != 0 {
		t.Fatalf("Move = %+v, %v", res, err)
	}
	for k, v := range vals {
		if got, err := to.Get(k); err != nil || got != v {
			t.Errorf("%s = %q, %v", k, got, err)
		}
	}
	if keys, err := from.Keys(); err != nil || len(keys) != 0 {
		t.Fatalf("left: %v, %v", keys, err)
	}
}
