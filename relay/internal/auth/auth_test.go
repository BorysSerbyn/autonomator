package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	Cost = Argon2{Time: 1, Memory: 8, Threads: 1}
	os.Exit(m.Run())
}

func TestUsers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.json")
	if _, err := LoadUsers(path); !errors.Is(err, ErrNoUsers) || !strings.Contains(err.Error(), "no "+path+", so no admin yet") {
		t.Fatal(err)
	}
	var u Users
	if err := u.SetPassword("me", Admin, "short"); err == nil {
		t.Fatal("a short password")
	}
	if err := u.SetPassword("me", Admin, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if err := u.Save(path); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", info.Mode())
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"hash": "$argon2id$v=19$m=8,t=1,p=1$`) || strings.Contains(string(b), "horse") {
		t.Fatalf("%s", b)
	}
	f, _ := LoadUsers(path)
	if got, ok := f.SignIn("me", "correct horse battery"); !ok || got.Role != Admin {
		t.Fatal("no sign-in")
	}
	for name, pw := range map[string]string{"me": "wrong horse battery", "you": "correct horse battery"} {
		if _, ok := f.SignIn(name, pw); ok {
			t.Errorf("%s signed in", name)
		}
	}
	other, _ := hash("correct horse battery")
	if other == u.Users[0].Hash || matches("$argon2id$v=19$m=8,t=0,p=1$AAAA$AAAA", "x") {
		t.Error("the same salt, or a broken hash matched")
	}
}

func TestSessions(t *testing.T) {
	dir := t.TempDir()
	var u Users
	_ = u.SetPassword("me", Admin, "correct horse battery")
	_ = u.Save(filepath.Join(dir, "users.json"))
	users := filepath.Join(dir, "users.json")
	path := filepath.Join(dir, "state", "sessions.json")
	s := OpenSessions(path, users)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	token, _ := s.Start(u.Users[0])
	if len(token) != 43 {
		t.Fatalf("token %q", token)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), token) {
		t.Fatal("token kept as is")
	}
	if got, _, ok := s.Check(token); !ok || got.Name != "me" {
		t.Fatal("not signed in")
	}
	now = now.Add(29 * 24 * time.Hour)
	if _, slid, ok := s.Check(token); !ok || !slid {
		t.Fatal("not slid")
	}
	reopened := OpenSessions(path, users)
	reopened.now = s.now
	now = now.Add(29 * 24 * time.Hour)
	if _, _, ok := reopened.Check(token); !ok {
		t.Fatal("the slide wasn't kept")
	}
	now = now.Add(31 * 24 * time.Hour)
	if _, _, ok := reopened.Check(token); ok {
		t.Fatal("past 30 days")
	}

	token, _ = s.Start(u.Users[0])
	s.End(token)
	if _, _, ok := s.Check(token); ok {
		t.Fatal("ended session")
	}
	token, _ = s.Start(u.Users[0])
	_ = u.SetPassword("me", Admin, "another horse battery")
	_ = u.Save(users)
	if _, _, ok := s.Check(token); ok {
		t.Fatal("a session outlived its password")
	}
	if _, _, ok := s.Check(""); ok {
		t.Fatal("no token")
	}
}

func TestBackoff(t *testing.T) {
	b := NewBackoff()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	b.now = func() time.Time { return now }
	for range 4 {
		b.Failed("1.2.3.4")
	}
	b.Failed("5.6.7.8")
	if b.Wait("1.2.3.4") != 0 {
		t.Fatal("waits before 5 failures")
	}
	var waits []time.Duration
	for range 11 {
		b.Failed("1.2.3.4")
		waits = append(waits, b.Wait("1.2.3.4"))
	}
	want := []time.Duration{1, 2, 4, 8, 16, 32, 64, 128, 256, 300, 300}
	for i := range want {
		if waits[i] != want[i]*time.Second {
			t.Fatalf("waits %v", waits)
		}
	}
	if b.Wait("5.6.7.8") != 0 {
		t.Fatal("another address waits")
	}
	b.Succeeded("1.2.3.4")
	if b.Wait("1.2.3.4") != 0 {
		t.Fatal("still waiting after a success")
	}
}
