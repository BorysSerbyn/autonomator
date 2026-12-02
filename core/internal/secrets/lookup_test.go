package secrets

import (
	"errors"
	"strings"
	"testing"
)

// failingStore can't be read, like a locked Keychain or keyring.
type failingStore struct{ *Memory }

func (failingStore) Get(string) (string, error) { return "", errors.New("the keychain is locked") }

// Lookup tells a secret that isn't stored from one that can't be read.
func TestLookup(t *testing.T) {
	m := NewMemory()
	if v, stored, err := Lookup(m, "k"); v != "" || stored || err != nil {
		t.Errorf("not stored: %q %v %v", v, stored, err)
	}
	_ = m.Set("k", "v")
	if v, stored, err := Lookup(m, "k"); v != "v" || !stored || err != nil {
		t.Errorf("stored: %q %v %v", v, stored, err)
	}
	if _, stored, err := Lookup(failingStore{NewMemory()}, "k"); stored || err == nil {
		t.Errorf("unreadable: %v %v", stored, err)
	}
}

// writeOnce fails writing one key, and reads another back wrong.
type badNewStore struct {
	*Memory
	fail, garble string
}

func (s badNewStore) Set(key, v string) error {
	if key == s.fail {
		return errors.New("the keychain is locked")
	}
	if key == s.garble {
		v += "!"
	}
	return s.Memory.Set(key, v)
}

// Move copies each secret to the new store, checks it reads back, and only
// then deletes the old one: a failure leaves it where it was, and running
// it again carries on. A key the new store has keeps its value.
func TestMove(t *testing.T) {
	from, to := NewMemory(), NewMemory()
	for k, v := range map[string]string{"a": "1", "b": "2", "c": "3", "d": "4"} {
		_ = from.Set(k, v)
	}
	_ = to.Set("d", "newer")
	res, err := Move(from, badNewStore{Memory: to, fail: "b", garble: "c"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Moved, ",") != "a,d" || len(res.Left) != 2 || res.Left["b"] == nil || res.Left["c"] == nil {
		t.Fatalf("Move = %+v", res)
	}
	if keys, _ := from.Keys(); strings.Join(keys, ",") != "b,c" {
		t.Fatalf("left in the old store: %v", keys)
	}
	if v, _ := to.Get("d"); v != "newer" {
		t.Fatalf("the new store's own value was replaced: %q", v)
	}
	// Again, once the new store works: the rest moves (c's garbled copy, now
	// in the new store, is the one there: written since, as far as Move knows).
	res, err = Move(from, to)
	if err != nil || strings.Join(res.Moved, ",") != "b,c" || len(res.Left) != 0 {
		t.Fatalf("again: %+v %v", res, err)
	}
	if keys, _ := from.Keys(); len(keys) != 0 {
		t.Fatalf("left: %v", keys)
	}
	if v, _ := to.Get("b"); v != "2" {
		t.Fatalf("b = %q", v)
	}
	// Nothing left: nothing to do.
	if res, err := Move(from, to); err != nil || len(res.Moved)+len(res.Left) != 0 {
		t.Fatalf("nothing: %+v %v", res, err)
	}
	// A store that can't list its keys can't be moved from.
	if _, err := Move(unlisted{}, to); err == nil {
		t.Fatal("moved from a store that can't list")
	}
	// One that can't be read: everything stays.
	_ = from.Set("e", "5")
	res, err = Move(unreadable{from}, to)
	if err != nil || len(res.Left) != 1 {
		t.Fatalf("unreadable: %+v %v", res, err)
	}
	if v, _ := from.Get("e"); v != "5" {
		t.Fatal("an unreadable secret was removed")
	}
}

// unreadable lists its keys but can't read them (a locked keychain).
type unreadable struct{ *Memory }

func (unreadable) Get(string) (string, error) { return "", errors.New("locked") }

// unlisted is a store that can't list its keys.
type unlisted struct{}

func (unlisted) Get(string) (string, error) { return "", ErrNotFound }
func (unlisted) Set(string, string) error   { return nil }
func (unlisted) Delete(string) error        { return nil }
