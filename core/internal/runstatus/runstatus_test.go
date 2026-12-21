package runstatus

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestContractExampleRoundTrip(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/examples/run-status.json")
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var s Status
	if err := dec.Decode(&s); err != nil {
		t.Fatal(err)
	}
	if s.SchemaVersion != SchemaVersion {
		t.Fatalf("schemaVersion = %d, want %d", s.SchemaVersion, SchemaVersion)
	}
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	_ = json.Unmarshal(raw, &a)
	_ = json.Unmarshal(out, &b)
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if !bytes.Equal(ja, jb) {
		t.Fatalf("round-trip mismatch:\n in: %s\nout: %s", ja, jb)
	}
}

func TestWhatMattersMostIsFirst(t *testing.T) {
	rows := []Entry{
		{Name: "b", Health: HealthOK}, {Name: "a", Health: HealthNone},
		{Name: "h:red", Remote: "h", Health: HealthError}, {Name: "z-yellow", Health: HealthAttention},
		{Name: "h:run", Remote: "h", Running: true, Health: HealthOK}, {Name: "z-run", Running: true, Health: HealthError},
		{Name: "h:a", Remote: "h", Health: HealthOK},
	}
	slices.SortFunc(rows, ByWhatMatters)
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	if !slices.Equal(names, []string{"z-run", "h:run", "z-yellow", "h:red", "a", "b", "h:a"}) {
		t.Fatalf("%q", names)
	}
}
