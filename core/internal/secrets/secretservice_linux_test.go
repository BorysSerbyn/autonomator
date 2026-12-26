package secrets

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func fakeSecretTool(t *testing.T) (items map[string]string, locked map[string]bool) {
	t.Helper()
	items, locked = map[string]string{}, map[string]bool{}
	orig := secretTool
	t.Cleanup(func() { secretTool = orig })
	secretTool = func(stdin string, args ...string) ([]byte, error) {
		notFound := exec.Command("false").Run()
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
			v, ok := items[args[2]+"/"+args[4]]
			switch {
			case !ok:
				return nil, nil
			case locked[args[4]]:
				return []byte("[/1]\nlabel = x\ncreated = 2026-12-26 01:34:27\n"), nil
			}
			return []byte("[/1]\nlabel = x\nsecret = " + v + "\ncreated = 2026-12-26 01:34:27\n"), nil
		case "clear":
			k := args[2] + "/" + args[4]
			if _, ok := items[k]; !ok || locked[args[4]] {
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
	if err := s.Delete("k"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("Delete from a locked keyring: %v", err)
	}
	if err := s.Delete("missing"); err != nil {
		t.Fatalf("deleting a missing key while locked: %v", err)
	}
}

func TestASecretStoredWhileItsReadIsntSaidToBeLocked(t *testing.T) {
	fakeSecretTool(t)
	s := SecretService{Service: "test.autono"}
	tool, stored := secretTool, false
	secretTool = func(stdin string, args ...string) ([]byte, error) {
		out, err := tool(stdin, args...)
		if args[0] == "lookup" && !stored {
			stored = true
			if err := s.Set("k", "v"); err != nil {
				t.Fatal(err)
			}
		}
		return out, err
	}
	if v, err := s.Get("k"); err != nil || v != "v" {
		t.Fatalf("Get = %q, %v", v, err)
	}
}
