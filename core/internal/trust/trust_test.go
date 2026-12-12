package trust

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReadsSurfacesAsBefore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trust.json")
	body := `{"schemaVersion":1,"routines":{"standup":{"surface":{"servers":["chat"],"tools":["send"]},"trustedAt":"2026-11-01T09:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	f, ok, err := Store{Path: path}.Load()
	if err != nil || !ok {
		t.Fatal(err)
	}
	rec := f.Routines["standup"]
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
		"is an LLM routine now":        {Surface: &Surface{}},
		"needs photos turned off now":  {Program: &Program{Executable: "aaa", Description: "d2", Secrets: []string{"key"}}, Consents: []string{"photos turned off"}},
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
	f, _, _ := st.Load()
	if rec := f.Routines["backup"]; rec.Surface != nil || !rec.Equal(old) {
		t.Fatalf("%+v", rec)
	}
}

func TestConsentChanges(t *testing.T) {
	old := Approval{Program: &Program{Executable: "aaa", Description: "d1"}, Consents: []string{"the notifications permission"}}
	cur := Approval{Program: &Program{Executable: "aaa", Description: "d2"}, Consents: []string{"the input-monitoring permission", "the notifications permission"}}
	if cur.Equal(old) {
		t.Fatal("a consent added changed nothing")
	}
	if got := cur.Changes(old); len(got) != 1 || got[0] != "needs the input-monitoring permission now" {
		t.Fatalf("%v", got)
	}
	if got := old.Changes(cur); !slices.Contains(got, "no longer needs the input-monitoring permission") {
		t.Fatalf("%v", got)
	}
	same := Approval{Program: &Program{Executable: "aaa", Description: "d1"}, Consents: []string{"the notifications permission", "the notifications permission"}}
	if !same.Equal(old) {
		t.Fatal("the same consents changed")
	}
}

func TestRecordsFromBeforePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trust.json")
	body := `{"schemaVersion":1,"routines":{"digest":{"surface":{"servers":["notify"],"tools":["notify_me"]},"trustedAt":"2026-11-01T09:00:00Z"},
		"backup":{"program":{"executable":"aaa","description":"d1","writes":false},"permissions":["notifications"],"holds":["photos"],"trustedAt":"2026-11-01T09:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	st := Store{Path: path}
	surface := &Surface{Servers: []string{"notify"}, Tools: []string{"notify_me"}}
	cur := Approval{Surface: surface, Consents: []string{"the notifications permission"}}
	f, _, _ := st.Load()
	backup := Approval{Program: &Program{Executable: "aaa", Description: "d1"}, Consents: []string{"photos turned off", "the notifications permission"}}
	if rec := f.Routines["backup"]; rec.Unrecorded() || !rec.Approves(backup) {
		t.Fatalf("a record with former permissions and holds: %+v", rec)
	}
	if rec := f.Routines["digest"]; !rec.Unrecorded() || !rec.Approves(cur) || len(rec.ChangesTo(cur)) != 0 {
		t.Fatalf("an old record: %+v", rec)
	}
	if err := st.Trust(map[string]Approval{"other": {Surface: &Surface{}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if f, _, _ = st.Load(); !f.Routines["digest"].Unrecorded() || f.Routines["other"].Unrecorded() {
		t.Fatalf("%+v", f.Routines)
	}
	if err := st.RecordConsents(map[string][]string{"digest": {"the notifications permission"}, "other": {"the camera permission"}}); err != nil {
		t.Fatal(err)
	}
	f, _, _ = st.Load()
	rec := f.Routines["digest"]
	if rec.Unrecorded() || !rec.Approves(cur) || len(f.Routines["other"].Consents) != 0 {
		t.Fatalf("recorded: %+v", f.Routines)
	}
	more := Approval{Surface: surface, Consents: []string{"the input-monitoring permission", "the notifications permission"}}
	if rec.Approves(more) || !slices.Contains(rec.ChangesTo(more), "needs the input-monitoring permission now") {
		t.Fatalf("a permission added after: %v", rec.ChangesTo(more))
	}
}
