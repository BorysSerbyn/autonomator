package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRegistryIsWellFormed(t *testing.T) {
	keyRE := regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)*$`)
	seen := map[string]bool{}
	for _, s := range Registry {
		if !keyRE.MatchString(s.Key) {
			t.Errorf("bad key %q", s.Key)
		}
		if seen[s.Key] {
			t.Errorf("duplicate key %q", s.Key)
		}
		seen[s.Key] = true
		if s.Description == "" {
			t.Errorf("%s: missing description", s.Key)
		}
		if _, err := s.Normalize(s.Default); err != nil {
			t.Errorf("%s: default is invalid: %v", s.Key, err)
		}
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		key, in string
		want    any
		wantErr bool
	}{
		{"llm.usage-limit", "50%", 50.0, false},
		{"llm.usage-limit", "75", 75.0, false},
		{"llm.usage-limit", "150%", nil, true},
		{"history.retention-days", "30", 30, false},
		{"history.retention-days", "0", nil, true},
		{"llm.budget.window", "20m", "20m", false},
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

func TestStorePreservesRestOfConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	orig := "# my servers\nmcpServers:\n  extra:\n    command: /bin/extra # keep me\n"
	if err := os.WriteFile(path, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Store{Path: path, Extra: RoutineSettings("standup", map[string]any{"schedule": "15 9 * * 1-5"})}

	if _, err := s.Set("llm.usage-limit", "40%"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set("routines.standup.enabled", "false"); err != nil {
		t.Fatal(err)
	}
	st, err := s.Get("llm.usage-limit")
	if err != nil || st.Value != 40.0 || st.IsDefault {
		t.Fatalf("Get = %+v, %v", st, err)
	}
	raw, _ := os.ReadFile(path)
	for _, want := range []string{"# my servers", "# keep me", "command: /bin/extra", "llm.usage-limit: 40"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("config lost %q:\n%s", want, raw)
		}
	}

	if _, err := s.Reset("llm.usage-limit"); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Get("llm.usage-limit")
	if !st.IsDefault || st.Value != 90.0 {
		t.Fatalf("after reset: %+v", st)
	}
	standup, _ := s.Get("routines.standup.enabled")
	if standup.Value != false {
		t.Fatalf("unrelated setting changed: %+v", standup)
	}
}

func TestStoreMissingFileAndUnknownKey(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "sub", "config.yaml")}
	all, err := s.List()
	if err != nil || len(all) != len(Registry) || !all[0].IsDefault {
		t.Fatalf("List on missing file: %v %v", all, err)
	}
	if _, err := s.Set("nope", "1"); err == nil {
		t.Fatal("want unknown key error")
	}
	if _, err := s.Set("history.retention-days", "7"); err != nil {
		t.Fatalf("Set should create the file and dir: %v", err)
	}
}

func TestRoutineSettings(t *testing.T) {
	keys := func(defs []Setting) map[string]any {
		m := map[string]any{}
		for _, d := range defs {
			m[d.Key] = d.Default
		}
		return m
	}
	manual := keys(RoutineSettings("adhoc", nil))
	if _, ok := manual["routines.adhoc.schedule"]; ok || manual["routines.adhoc.enabled"] != true ||
		manual["routines.adhoc.timeout"] != "20m" || manual["routines.adhoc.effort"] != "default" {
		t.Fatalf("manual-only routines get no schedule fields but the rest: %v", manual)
	}
	s := RoutineSettings("standup", map[string]any{"schedule": "15 9 * * 1-5", "timeout": "5m"})
	got := keys(s)
	if got["routines.standup.schedule"] != "15 9 * * 1-5" || got["routines.standup.staleness"] != "1h" || got["routines.standup.timeout"] != "5m" {
		t.Fatalf("scheduled, defaults from the file: %v", got)
	}
	for _, def := range s {
		if def.Default == nil {
			continue // no default: unset until a file or setting gives one
		}
		if _, err := def.Normalize(def.Default); err != nil {
			t.Errorf("%s default invalid: %v", def.Key, err)
		}
	}
	st := Store{Path: filepath.Join(t.TempDir(), "c.yaml"), Extra: s}
	if _, err := st.Set("routines.standup.schedule", "every morning"); err == nil {
		t.Fatal("bad cron accepted")
	}
	if _, err := st.Set("routines.standup.schedule", "0 9 * * 1-5"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Set("routines.standup.effort", "extreme"); err == nil {
		t.Fatal("bad effort accepted")
	}
	if _, err := st.Set("routines.standup.timeout", "90m"); err != nil {
		t.Fatal(err)
	}
	if _, err := (Store{Path: st.Path}).Set("routines.standup.enabled", "true"); err == nil {
		t.Fatal("routine setting must be unknown without its routine")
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
	if _, err := list.Normalize([]any{1}); err == nil {
		t.Fatal("non-text item accepted")
	}
	if v, _ := list.Parse(""); fmt.Sprint(v) != "[]" {
		t.Fatalf("empty list: %v", v)
	}

	// Round trip through the config file: written as a YAML list, read back as one.
	st := Store{Path: filepath.Join(t.TempDir(), "c.yaml"), Extra: []Setting{list, {Key: "x.folder", Type: TypePath}}}
	if _, err := st.Set("x.tools", "Bash,Edit"); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Get("x.tools"); err != nil || fmt.Sprint(got.Value) != "[Bash Edit]" {
		t.Fatalf("round trip: %v %v", got.Value, err)
	}
	if _, err := st.Set("x.folder", ""); err == nil {
		t.Fatal("empty path accepted")
	}
	home, _ := os.UserHomeDir()
	if p, _ := ExpandPath("~/code/x"); p != filepath.Join(home, "code/x") {
		t.Fatalf("expand: %s", p)
	}
	if p, _ := ExpandPath("/abs"); p != "/abs" {
		t.Fatalf("absolute paths stay: %s", p)
	}
}

// A routine file's values become canonical defaults (a YAML list is []any).
func TestRoutineSettingsNormalizeFileValues(t *testing.T) {
	for _, s := range RoutineSettings("r", map[string]any{"builtinTools": []any{"Read", "Grep"}, "timeout": "5m"}) {
		if s.Key == "routines.r.builtinTools" {
			if got, ok := s.Default.([]string); !ok || len(got) != 2 || got[0] != "Read" {
				t.Fatalf("builtinTools default %#v", s.Default)
			}
		}
	}
}

// A config an older version wrote reads with the new keys, and the next
// change rewrites it so; a retired setting doesn't come back through a reset.
func TestRetiredSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	old := "settings:\n  notifications.failures: false\n  notifications.on-click: none\n  history.retention-days: 30\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Store{Path: path}
	if v, err := s.Values(); err != nil || v.Bool("runs.failure-notifications") {
		t.Fatalf("renamed setting not read: %v", err)
	}
	if _, err := s.Set("history.retention-days", "60"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "notifications.") || !strings.Contains(string(raw), "runs.failure-notifications: false") {
		t.Fatalf("not rewritten:\n%s", raw)
	}
	if _, err := s.Reset("runs.failure-notifications"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Values(); !v.Bool("runs.failure-notifications") {
		t.Fatal("reset didn't restore the default")
	}
	// A new key already set wins over the old one.
	_ = os.WriteFile(path, []byte("settings:\n  notifications.failures: false\n  runs.failure-notifications: true\n"), 0o600)
	if v, _ := s.Values(); !v.Bool("runs.failure-notifications") {
		t.Fatal("old key overrode the new one")
	}
	for old, key := range Retired {
		if _, ok := Lookup(old); ok {
			t.Errorf("%s is retired but still declared", old)
		}
		if _, ok := Lookup(key); key != "" && !ok {
			t.Errorf("%s retires to undeclared %s", old, key)
		}
	}
}

func TestValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("settings:\n  history.retention-days: 30\n  llm.budget.window: 2h\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	extra := RoutineSettings("r", map[string]any{"builtinTools": []any{"Read"}})
	v, err := (Store{Path: path, Extra: extra}).Values()
	if err != nil {
		t.Fatal(err)
	}
	if v.Int("history.retention-days") != 30 || v.String("llm.backend") != "api" || !v.Bool("runs.failure-notifications") ||
		v.Float("llm.budget.weekly-usd") != 20 || !slices.Equal(v.List("routines.r.builtinTools"), []string{"Read"}) {
		t.Fatalf("values: %+v", v)
	}
	if d, err := v.Duration("llm.budget.window"); err != nil || d != 2*time.Hour {
		t.Fatalf("duration: %v %v", d, err)
	}
	if _, err := v.Get("no.such"); err == nil || v.Value("no.such") != nil {
		t.Fatal("an undeclared key has a value")
	}
}

// A setting that explains its choices explains each of them, and nothing else.
func TestEnumHelpCoversTheChoices(t *testing.T) {
	for _, s := range Registry {
		if s.EnumHelp == nil {
			continue
		}
		for _, v := range s.Enum {
			if s.EnumHelp[v] == "" {
				t.Errorf("%s: no help for %q", s.Key, v)
			}
		}
		if len(s.EnumHelp) != len(s.Enum) {
			t.Errorf("%s: help for values it doesn't have: %v", s.Key, s.EnumHelp)
		}
	}
}

// Former enum values (llm.backend's claude-api and local) are read as the one they became, shown so, and taken by
// `settings set`. local moves llm.local.* to llm.api.*, and meant Ollama on this machine unless it named another
// server; claude-api drops them. The next change writes the file so.
func TestEnumAliases(t *testing.T) {
	for _, tc := range []struct{ file, url string }{
		{"llm.backend: claude-api\n", "https://api.anthropic.com"},
		{"llm.backend: claude-api\n  llm.local.url: http://gpu:8000/v1\n", "https://api.anthropic.com"},
		{"llm.backend: local\n", "http://localhost:11434/v1"},
		{"llm.backend: local\n  llm.local.url: http://gpu:8000/v1\n  llm.local.model: qwen3:8b\n  llm.local.keep-alive: 5m\n", "http://gpu:8000/v1"},
	} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte("settings:\n  "+tc.file), 0o600); err != nil {
			t.Fatal(err)
		}
		s := Store{Path: path}
		if st, err := s.Get("llm.backend"); err != nil || st.Value != "api" || st.ValueText != "api" || st.IsDefault {
			t.Fatalf("get: %+v %v", st, err)
		}
		v, _ := s.Values()
		if v.String("llm.api.url") != tc.url {
			t.Errorf("%q: url %s, want %s", tc.file, v.String("llm.api.url"), tc.url)
		}
		if strings.Contains(tc.file, "qwen") && (v.String("llm.api.model") != "qwen3:8b" || v.String("llm.api.keep-alive") != "5m") {
			t.Errorf("llm.local.* not retired to llm.api.*: %v %v", v.String("llm.api.model"), v.String("llm.api.keep-alive"))
		}
		states, _ := s.List()
		for _, st := range states {
			if st.Key == "llm.budget.window" && st.Inactive != "" {
				t.Errorf("the api backend's settings are inactive: %q", st.Inactive)
			}
		}
		if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), strings.SplitN(tc.file, "\n", 2)[0]) {
			t.Errorf("the file was rewritten:\n%s", raw)
		}
		if _, err := s.Set("history.retention-days", "30"); err != nil {
			t.Fatal(err)
		}
		if v, _ := s.Values(); v.String("llm.api.url") != tc.url {
			t.Errorf("%q: after a change, url %s", tc.file, v.String("llm.api.url"))
		}
		raw, _ := os.ReadFile(path)
		if !strings.Contains(string(raw), "llm.backend: api") || strings.Contains(string(raw), "llm.local") {
			t.Errorf("a change didn't write the former value as it is now:\n%s", raw)
		}
		if _, err := s.Reset("llm.api.url"); err != nil {
			t.Fatal(err)
		}
		if v, _ := s.Values(); v.String("llm.api.url") != "https://api.anthropic.com" {
			t.Errorf("%q: reset undone: %s", tc.file, v.String("llm.api.url"))
		}
	}
	if st, err := (Store{Path: filepath.Join(t.TempDir(), "c.yaml")}).Set("llm.backend", "local"); err != nil || st.Value != "api" {
		t.Errorf("set local: %+v %v", st, err)
	}
	def, _ := Lookup("llm.backend")
	if got := def.Canonical("codex"); got != "codex" {
		t.Errorf("canonical codex: %q", got)
	}
	if _, err := def.Parse("apis"); err == nil {
		t.Error("an unknown value was taken")
	}
}
