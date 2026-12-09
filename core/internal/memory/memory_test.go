package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStore(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	g, err := s.Add(Global, "  Weeks start on Monday ")
	if err != nil || g.Text != "Weeks start on Monday" {
		t.Fatal(g, err)
	}
	if _, err := s.Add(Global, "Weeks start on Monday"); err == nil {
		t.Fatal("duplicate accepted")
	}
	a, _ := s.Add("standup", "The team's thread is in #eng-updates")
	_, _ = s.Add("other", "not for standup")
	r, _ := s.Render("standup")
	if !strings.Contains(r, "Weeks start on Monday") || !strings.Contains(r, "#eng-updates") || strings.Contains(r, "not for standup") {
		t.Fatalf("render: %s", r)
	}
	if r, _ := s.Render("nobody"); !strings.Contains(r, "Monday") {
		t.Fatalf("a routine without its own memories gets the global ones: %q", r)
	}
	path := filepath.Join(s.Dir, "standup.md")
	b, _ := os.ReadFile(path)
	_ = os.WriteFile(path, append([]byte("My own note.\n"), b...), 0o600)
	e, err := s.Edit(a.ID, "The team's thread is in #team-standup")
	if err != nil || e.ID == a.ID {
		t.Fatal(e, err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "My own note.") || !strings.Contains(string(b), "standup") {
		t.Fatalf("file: %s", b)
	}
	if _, err := s.Remove(g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remove(g.ID); err == nil {
		t.Fatal("removed twice")
	}
	if err := s.Replace("standup", []string{"one", "one", " two "}); err != nil {
		t.Fatal(err)
	}
	if ms, _ := s.List("standup"); len(ms) != 2 || ms[1].Text != "two" {
		t.Fatalf("replace: %+v", ms)
	}
	if err := s.Forget("standup"); err != nil {
		t.Fatal(err)
	}
	if ms, _ := s.List("standup"); len(ms) != 0 {
		t.Fatal("forgot nothing")
	}
}
