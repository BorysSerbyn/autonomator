package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		key, in string
		want    any
		wantErr bool
	}{
		{"llm.usage-limit", "50%", 50.0, false},
		{"llm.usage-limit", "150%", nil, true},
		{"history.retention-days", "0", nil, true},
		{"llm.budget.window", "soon", nil, true},
	}
	for _, c := range cases {
		def, ok := Lookup(c.key)
		if !ok {
			t.Fatalf("no setting %s", c.key)
		}
		got, err := def.Parse(c.in)
		if (err != nil) != c.wantErr || (!c.wantErr && got != c.want) {
			t.Errorf("Parse(%s, %q) = %v, %v; want %v (err=%v)", c.key, c.in, got, err, c.want, c.wantErr)
		}
	}
}

func read(t *testing.T, s Store) Values {
	t.Helper()
	saved, err := s.Saved()
	if err != nil {
		t.Fatal(err)
	}
	v, err := ValuesOf(Registry, saved)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestStorePreservesRestOfConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	orig := "# my machines\nremotes:\n  extra:\n    destination: me@extra # keep me\n"
	if err := os.WriteFile(path, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Store{Path: path}
	for key, value := range map[string]string{"llm.usage-limit": "40%", "history.retention-days": "7"} {
		if err := s.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := read(t, s).Get("llm.usage-limit"); err != nil || st.Value != 40.0 || st.IsDefault {
		t.Fatalf("Get = %+v, %v", st, err)
	}
	raw, _ := os.ReadFile(path)
	for _, want := range []string{"# my machines", "# keep me", "destination: me@extra", "llm.usage-limit: 40"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("config lost %q:\n%s", want, raw)
		}
	}

	if err := s.Reset("llm.usage-limit"); err != nil {
		t.Fatal(err)
	}
	if st, _ := read(t, s).Get("llm.usage-limit"); !st.IsDefault || st.Value != 90.0 {
		t.Fatalf("after reset: %+v", st)
	}
	if st, _ := read(t, s).Get("history.retention-days"); st.Value != 7 {
		t.Fatalf("unrelated setting changed: %+v", st)
	}
}

func TestStoreMissingFileAndUnknownKey(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "sub", "config.yaml")}
	if all := read(t, s).States(); len(all) != len(Registry) || !all[0].IsDefault {
		t.Fatalf("a missing file: %v", all)
	}
	if err := s.Set("nope", "1"); err == nil {
		t.Fatal("want unknown key error")
	}
	if err := s.Set("history.retention-days", "7"); err != nil {
		t.Fatalf("Set should create the file and dir: %v", err)
	}
}

func TestListAndPathTypes(t *testing.T) {
	list := Setting{Key: "x.tools", Type: TypeList, Enum: []string{"Bash", "Read", "Edit"}}
	if v, err := list.Parse(" Bash, Read ,"); err != nil || fmt.Sprint(v) != "[Bash Read]" {
		t.Fatalf("parse: %v %v", v, err)
	}
	if _, err := list.Parse("Bash,Rm"); err == nil {
		t.Fatal("item outside Enum accepted")
	}
	if v, err := list.Normalize([]any{"Edit"}); err != nil || fmt.Sprint(v) != "[Edit]" {
		t.Fatalf("normalize from YAML: %v %v", v, err)
	}
	v, err := ValuesOf([]Setting{list}, map[string]any{"x.tools": list.Text([]string{"Bash", "Edit"})})
	if got, _ := v.Get("x.tools"); err != nil || fmt.Sprint(got.Value) != "[Bash Edit]" {
		t.Fatalf("round trip: %v %v", got.Value, err)
	}
	if _, err := (Setting{Key: "x.folder", Type: TypePath}).Parse(""); err == nil {
		t.Fatal("empty path accepted")
	}
	home, _ := os.UserHomeDir()
	if p, _ := ExpandPath("~/code/x"); p != filepath.Join(home, "code/x") {
		t.Fatalf("expand: %s", p)
	}
}
