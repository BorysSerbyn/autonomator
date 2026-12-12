package trust

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadsSurfacesAsBefore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trust.json")
	body := `{"schemaVersion":1,"installations":{"standup":{"surface":{"servers":["chat"],"tools":["send"]},"trustedAt":"2026-11-01T09:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Store{Path: path}.Load()
	if err != nil {
		t.Fatal(err)
	}
	rec := f.Installations["standup"]
	cur := Approval{Surface: &Surface{Servers: []string{"chat"}, Tools: []string{"send"}}}
	if rec.Program != nil || !cur.Equal(rec.Approval) {
		t.Fatalf("%+v", rec)
	}
}

func TestProgramChanges(t *testing.T) {
	old := Approval{Program: &Program{Executable: "aaa", Description: "d1", Secrets: []string{"key"}}}
	same := Approval{Program: &Program{Executable: "aaa", Description: "d1", Secrets: []string{"key"}}}
	if !same.Equal(old) || len(same.Changes(old)) != 0 {
		t.Fatal("the same program changed")
	}
	for want, cur := range map[string]Approval{
		"has another executable":       {Program: &Program{Executable: "bbb", Description: "d1", Secrets: []string{"key"}}},
		"changes its description file": {Program: &Program{Executable: "aaa", Description: "d2", Secrets: []string{"key"}}},
		"now writes":                   {Program: &Program{Executable: "aaa", Description: "d2", Writes: true, Secrets: []string{"key"}}},
		"adds secret other":            {Program: &Program{Executable: "aaa", Description: "d2", Secrets: []string{"key", "other"}}},
		"is a prompt now":              {Surface: &Surface{}},
	} {
		if cur.Equal(old) || !strings.Contains(strings.Join(cur.Changes(old), "; "), want) {
			t.Errorf("%s: %v", want, cur.Changes(old))
		}
	}
	path := filepath.Join(t.TempDir(), "trust.json")
	st := Store{Path: path}
	if err := st.Trust(map[string]Approval{"backup": old}, time.Now()); err != nil {
		t.Fatal(err)
	}
	f, _ := st.Load()
	if rec := f.Installations["backup"]; rec.Surface != nil || !rec.Equal(old) {
		t.Fatalf("%+v", rec)
	}
}
