package secrets

import (
	"errors"
	"testing"
)

func TestRememberedSeesItsOwnWritesAndOthersAfterForget(t *testing.T) {
	under := NewMemory()
	r := Remember(under)
	if _, err := r.Get("token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing secret: %v", err)
	}
	if err := r.Set("token", "one"); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.Get("token"); v != "one" {
		t.Fatalf("after its own write: %q", v)
	}
	_ = under.Set("token", "two")
	if v, _ := r.Get("token"); v != "one" {
		t.Fatalf("read again before forgetting: %q", v)
	}
	r.forget()
	if v, _ := r.Get("token"); v != "two" {
		t.Fatalf("after forgetting: %q", v)
	}
	if err := r.Delete("token"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get("token"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after its own delete: %v", err)
	}
}
