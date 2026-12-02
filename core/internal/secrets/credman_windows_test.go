package secrets

import (
	"errors"
	"strings"
	"testing"
)

// fakeCredentials stands in for Credential Manager: tests never touch it.
type fakeCredentials map[string][]byte

func (f fakeCredentials) read(target string) ([]byte, error) {
	b, ok := f[target]
	if !ok {
		return nil, ErrNotFound
	}
	return b, nil
}

func (f fakeCredentials) write(target, _ string, blob []byte) error {
	if len(blob) > credBlobMax {
		return errors.New("too big")
	}
	f[target] = append([]byte(nil), blob...)
	return nil
}

func (f fakeCredentials) delete(target string) error {
	if _, ok := f[target]; !ok {
		return ErrNotFound
	}
	delete(f, target)
	return nil
}

func (f fakeCredentials) targets(filter string) ([]string, error) {
	var out []string
	for t := range f {
		if strings.HasPrefix(t, strings.TrimSuffix(filter, "*")) {
			out = append(out, t)
		}
	}
	return out, nil
}

func fakeStore(t *testing.T) fakeCredentials {
	f := fakeCredentials{}
	old := credStore
	credStore = f
	t.Cleanup(func() { credStore = old })
	return f
}

func TestCredentialManagerRoundTrip(t *testing.T) {
	f := fakeStore(t)
	c := CredentialManager{Service: "dev.test"}
	if _, err := c.Get("k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	long := strings.Repeat("token-", 2000) // past one credential
	for _, v := range []string{"short", long, "short again", ""} {
		if err := c.Set("k", v); err != nil {
			t.Fatal(err)
		}
		got, err := c.Get("k")
		if err != nil || got != v {
			t.Fatalf("got %d bytes, %v; want %d", len(got), err, len(v))
		}
	}
	if len(f) != 1 {
		t.Errorf("a short value left parts behind: %v", keys(f))
	}
	if err := c.Set("k", long); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete("k"); err != nil {
		t.Fatal(err)
	}
	if len(f) != 0 {
		t.Errorf("delete left %v", keys(f))
	}
	if err := c.Delete("k"); err != nil {
		t.Errorf("deleting a missing key: %v", err)
	}
}

func TestCredentialManagerByHand(t *testing.T) {
	f := fakeStore(t)
	f["dev.test:k"] = []byte("typed in")
	if got, err := (CredentialManager{Service: "dev.test"}).Get("k"); err != nil || got != "typed in" {
		t.Fatalf("%q, %v", got, err)
	}
}

func keys(m fakeCredentials) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Keys lists the service's keys, a value in parts once.
func TestCredentialManagerKeys(t *testing.T) {
	f := fakeStore(t)
	c := CredentialManager{Service: "dev.old"}
	_ = c.Set("short", "v")
	_ = c.Set("long", strings.Repeat("x", 3*credBlobMax))
	_ = CredentialManager{Service: "dev.other"}.Set("theirs", "v")
	keys, err := c.Keys()
	if err != nil || strings.Join(keys, ",") != "long,short" {
		t.Fatalf("Keys = %v, %v (%d credentials)", keys, err, len(f))
	}
}
