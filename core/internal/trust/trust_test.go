package trust

import (
	"encoding/json"
	"strings"
	"testing"
)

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
}

func TestAnApprovalSavedAndReadBackIsTheSame(t *testing.T) {
	for _, ap := range []Approval{
		{Surface: &Surface{Servers: []string{"b", "a"}, Plugins: map[string]any{"mail": map[string]any{"most": 3, "to": []any{"me"}}}}},
		{Stream: &Stream{Program: Program{Executable: "aaa", Secrets: []string{}}, Events: map[string]string{}}, Trigger: &Trigger{Stream: "s"}},
	} {
		raw, err := json.Marshal(ap)
		if err != nil {
			t.Fatal(err)
		}
		var read Approval
		if err := json.Unmarshal(raw, &read); err != nil {
			t.Fatal(err)
		}
		if !ap.Equal(read) || !read.Equal(ap) {
			t.Errorf("%s isn't the same once read back: %v", raw, ap.Changes(read))
		}
	}
}
