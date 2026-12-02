package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

// formerNames makes the app one that was renamed, for the test.
func formerNames(t *testing.T) {
	t.Helper()
	orig := product.Former
	product.Former.Name, product.Former.Command, product.Former.Folder = "Old Automator", "oldauto", "old-automator"
	t.Cleanup(func() { product.Former = orig })
}

// testHome gives the test a home of its own (and the OS's config folder in it).
func testHome(t *testing.T) (configDir string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// migrate runs `migrate --json` with the default config, as the installer
// does, with args after.
func migrate(t *testing.T, args ...string) (engine.Migration, error) {
	t.Helper()
	root := NewRoot(nil)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"migrate", "--json"}, args...))
	err := root.Execute()
	var m engine.Migration
	if jerr := json.Unmarshal(out.Bytes(), &m); jerr != nil {
		t.Fatalf("migrate --json: %v: %s %s", jerr, out.String(), errOut.String())
	}
	return m, err
}

// An install made under the former names is moved to the app's: its data
// folder (a link left at the former path), its secrets (gone from the former
// service once copied), Claude Code's status line (still wrapping mine) and
// Claude Code's and Codex's MCP server. Again, nothing is left to do.
func TestMigrate(t *testing.T) {
	formerNames(t)
	configDir := testHome(t)
	former, own := filepath.Join(configDir, "old-automator"), filepath.Join(configDir, product.Folder)
	for path, body := range map[string]string{
		"config.yaml":         "settings:\n  history.retention-days: 30\n",
		"routines/a.prompt":   "---\nautomator:\n  schedule: daily\n---\nhi\n",
		"statusline.json":     `{"statusLine":{"type":"command","command":"echo mine"}}`,
		"history/run-1/x.txt": "kept",
	} {
		p := filepath.Join(former, filepath.FromSlash(path))
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldSecrets := secrets.NewMemory()
	_ = oldSecrets.Set("anthropic", "sk-1")
	_ = oldSecrets.Set("notes.oauth", `{"token":"t"}`)
	origFormer := formerSecretStore
	formerSecretStore = func() secrets.Store { return oldSecrets }
	t.Cleanup(func() {
		formerSecretStore = origFormer
		_ = testSecrets.Delete("anthropic")
		_ = testSecrets.Delete("notes.oauth")
	})
	claudeDir, codexDir := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	t.Setenv("CODEX_HOME", codexDir)
	engine.ForgetCodexMCP()
	oldExe := filepath.ToSlash(filepath.Join(t.TempDir(), "Old Automator.app", "Contents", "MacOS", "oldauto"))
	settings := filepath.Join(claudeDir, "settings.json")
	_ = os.WriteFile(settings, []byte(`{"theme":"dark","statusLine":{"type":"command","command":"'`+oldExe+`' usage statusline"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(claudeDir, ".claude.json"), []byte(`{"mcpServers":{"oldauto":{"command":"`+oldExe+`","args":["mcp","serve"]},"other":{"command":"x"}}}`), 0o600)
	_ = os.WriteFile(filepath.Join(codexDir, "servers.json"), []byte(`[{"name":"oldauto","transport":{"type":"stdio","command":"`+oldExe+`","args":["mcp","serve"]}}]`), 0o600)

	m, err := migrate(t)
	if err != nil {
		t.Fatalf("migrate: %v %+v", err, m)
	}
	did := map[string]string{}
	for _, s := range m.Steps {
		did[s.Step] = s.Did
		if s.Problem != "" {
			t.Errorf("%s: %s", s.Step, s.Problem)
		}
	}
	for _, step := range []string{engine.MigrateStepData, engine.MigrateStepSecrets, engine.MigrateStepStatusLine, engine.MigrateStepClaudeMCP, engine.MigrateStepCodexMCP} {
		if did[step] == "" {
			t.Errorf("%s: nothing done (%+v)", step, m)
		}
	}
	// The data, in the app's folder; the former path leads there.
	if b, err := os.ReadFile(filepath.Join(own, "history", "run-1", "x.txt")); err != nil || string(b) != "kept" {
		t.Fatalf("the data wasn't moved: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(former, "config.yaml")); err != nil || !strings.Contains(string(b), "retention") {
		t.Fatalf("the former path doesn't lead to the data: %v", err)
	}
	if fi, err := os.Lstat(former); err != nil || fi.IsDir() {
		t.Fatalf("the former path isn't a link: %v", err)
	}
	if out, err := cli(t, filepath.Join(own, "config.yaml"), "settings", "get", "history.retention-days"); err != nil || !strings.Contains(out, "30") {
		t.Fatalf("settings after the move: %s %v", out, err)
	}
	// The secrets, under the app's service only.
	for k, want := range map[string]string{"anthropic": "sk-1", "notes.oauth": `{"token":"t"}`} {
		if v, err := testSecrets.Get(k); err != nil || v != want {
			t.Errorf("secret %s = %q, %v", k, v, err)
		}
	}
	if keys, _ := oldSecrets.Keys(); len(keys) != 0 {
		t.Errorf("left under the former service: %v", keys)
	}
	// The status line runs this app, still wrapping mine; the rest of the settings kept.
	b, _ := os.ReadFile(settings)
	if strings.Contains(string(b), "oldauto") || !strings.Contains(string(b), `"theme": "dark"`) || !strings.Contains(string(b), "usage statusline") {
		t.Errorf("Claude Code's settings: %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(own, "statusline.json")); !strings.Contains(string(b), "echo mine") {
		t.Errorf("my status line was lost: %s", b)
	}
	// The MCP servers: the app's in place of the former one's, others kept.
	b, _ = os.ReadFile(filepath.Join(claudeDir, ".claude.json"))
	if strings.Contains(string(b), "oldauto") || !strings.Contains(string(b), `"autono"`) || !strings.Contains(string(b), `"other"`) {
		t.Errorf("Claude Code's MCP servers: %s", b)
	}
	b, _ = os.ReadFile(filepath.Join(codexDir, "servers.json"))
	if strings.Contains(string(b), "oldauto") || !strings.Contains(string(b), `"name":"autono"`) {
		t.Errorf("Codex's MCP servers: %s", b)
	}

	// Again: nothing to do, nothing changed.
	engine.ForgetCodexMCP()
	m, err = migrate(t)
	if err != nil {
		t.Fatalf("again: %v %+v", err, m)
	}
	for _, s := range m.Steps {
		if s.Did != "" || s.Problem != "" {
			t.Errorf("again, %s: %+v", s.Step, s)
		}
	}
}

// A rename of the name only (Chrono Automator to Chrono Auto: its command,
// folder, bundle ID and Keychain service kept), with the former.env giving
// only FORMER_NAME or every former name, those kept the same as the app's:
// the data folder, the secrets and Claude Code's and Codex's MCP server are
// left as they are (none is moved onto itself), and Claude Code's status
// line, which runs the former app (--former-app, the installer's), runs this
// one. Again, nothing is left to do.
func TestMigrateNameOnly(t *testing.T) {
	for _, tc := range []struct {
		name            string
		command, folder string
	}{
		{"FORMER_NAME only", "", ""},
		{"the other former names the app's own", product.Command, product.Folder},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orig := product.Former
			product.Former.Name, product.Former.Command, product.Former.Folder = "Old Name", tc.command, tc.folder
			t.Cleanup(func() { product.Former = orig })
			configDir := testHome(t)
			own := filepath.Join(configDir, product.Folder)
			_ = os.MkdirAll(filepath.Join(own, "history", "run-1"), 0o700)
			_ = os.WriteFile(filepath.Join(own, "config.yaml"), []byte("settings:\n  history.retention-days: 30\n"), 0o600)
			_ = os.WriteFile(filepath.Join(own, "history", "run-1", "x.txt"), []byte("kept"), 0o600)
			// The former service is the app's own: one store, which a move
			// onto itself would empty.
			_ = testSecrets.Set("anthropic", "sk-1")
			origFormer := formerSecretStore
			formerSecretStore = func() secrets.Store { return testSecrets }
			t.Cleanup(func() { formerSecretStore = origFormer; _ = testSecrets.Delete("anthropic") })
			claudeDir, codexDir := t.TempDir(), t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
			t.Setenv("CODEX_HOME", codexDir)
			engine.ForgetCodexMCP()
			formerApp := filepath.Join(t.TempDir(), "Old Name.app")
			oldExe := filepath.ToSlash(filepath.Join(formerApp, "Contents", "MacOS", product.Command))
			settings := filepath.Join(claudeDir, "settings.json")
			_ = os.WriteFile(settings, []byte(`{"theme":"dark","statusLine":{"type":"command","command":"'`+oldExe+`' usage statusline"}}`), 0o600)
			claudeJSON := `{"mcpServers":{"` + product.Command + `":{"command":"/home/me/.local/bin/` + product.Command + `","args":["mcp","serve"]}}}`
			codexJSON := `[{"name":"` + product.Command + `","transport":{"type":"stdio","command":"/home/me/.local/bin/` + product.Command + `","args":["mcp","serve"]}}]`
			_ = os.WriteFile(filepath.Join(claudeDir, ".claude.json"), []byte(claudeJSON), 0o600)
			_ = os.WriteFile(filepath.Join(codexDir, "servers.json"), []byte(codexJSON), 0o600)

			m, err := migrate(t, "--former-app", formerApp)
			if err != nil {
				t.Fatalf("migrate: %v %+v", err, m)
			}
			if m.From != "Old Name" {
				t.Errorf("from %q", m.From)
			}
			for _, s := range m.Steps {
				if s.Problem != "" {
					t.Errorf("%s: %s", s.Step, s.Problem)
				}
				if (s.Step == engine.MigrateStepStatusLine) != (s.Did != "") {
					t.Errorf("%s: %+v", s.Step, s)
				}
			}
			if b, err := os.ReadFile(filepath.Join(own, "history", "run-1", "x.txt")); err != nil || string(b) != "kept" {
				t.Errorf("the data folder: %v", err)
			}
			if fi, err := os.Lstat(own); err != nil || !fi.IsDir() {
				t.Errorf("the data folder isn't a folder: %v", err)
			}
			if v, err := testSecrets.Get("anthropic"); err != nil || v != "sk-1" {
				t.Errorf("the secret: %q, %v", v, err)
			}
			b, _ := os.ReadFile(settings)
			if strings.Contains(string(b), "Old Name.app") || !strings.Contains(string(b), "usage statusline") || !strings.Contains(string(b), `"theme": "dark"`) {
				t.Errorf("Claude Code's settings: %s", b)
			}
			if b, _ := os.ReadFile(filepath.Join(claudeDir, ".claude.json")); string(b) != claudeJSON {
				t.Errorf("Claude Code's MCP servers changed: %s", b)
			}
			if b, _ := os.ReadFile(filepath.Join(codexDir, "servers.json")); string(b) != codexJSON {
				t.Errorf("Codex's MCP servers changed: %s", b)
			}

			// Again: nothing to do.
			engine.ForgetCodexMCP()
			m, err = migrate(t, "--former-app", formerApp)
			if err != nil {
				t.Fatalf("again: %v %+v", err, m)
			}
			for _, s := range m.Steps {
				if s.Did != "" || s.Problem != "" {
					t.Errorf("again, %s: %+v", s.Step, s)
				}
			}
		})
	}
}

// Secrets that can't be moved stay where they are, and migrate says so and
// fails; once they can, running it again moves them.
func TestMigrateSecretsLeft(t *testing.T) {
	formerNames(t)
	testHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	oldSecrets := secrets.NewMemory()
	_ = oldSecrets.Set("left-key", "v")
	locked := true
	origFormer := formerSecretStore
	formerSecretStore = func() secrets.Store {
		if locked {
			return lockedStore{oldSecrets}
		}
		return oldSecrets
	}
	t.Cleanup(func() { formerSecretStore = origFormer; _ = testSecrets.Delete("left-key") })
	m, err := migrate(t)
	if err == nil || !m.Problems() {
		t.Fatalf("a locked store: %v %+v", err, m)
	}
	if v, _ := oldSecrets.Get("left-key"); v != "v" {
		t.Fatal("a secret that couldn't be copied was removed")
	}
	locked = false
	if m, err := migrate(t); err != nil || m.Problems() {
		t.Fatalf("again: %v %+v", err, m)
	}
	if v, _ := testSecrets.Get("left-key"); v != "v" {
		t.Fatal("not moved the second time")
	}
}

type lockedStore struct{ *secrets.Memory }

func (lockedStore) Get(string) (string, error) { return "", os.ErrPermission }

// An app with no former name has nothing to migrate.
func TestMigrateNoFormerName(t *testing.T) {
	testHome(t)
	m, err := migrate(t)
	if err != nil || m.From != "" || len(m.Steps) != 0 {
		t.Fatalf("%v %+v", err, m)
	}
}

// Until the former folder is moved, the app uses it where it is; once it
// is, the app's own. Both there: the app's is used, the former left alone.
func TestMigrateDataAdoptsThenMoves(t *testing.T) {
	formerNames(t)
	configDir := testHome(t)
	former, own := filepath.Join(configDir, "old-automator"), filepath.Join(configDir, product.Folder)
	_ = os.MkdirAll(former, 0o700)
	if p, _ := configPath(NewRoot(nil)); p != filepath.Join(former, "config.yaml") {
		t.Fatalf("before the move: %s", p)
	}
	if s := engine.MigrateData(); s.Did == "" || s.Problem != "" {
		t.Fatalf("move: %+v", s)
	}
	if p, _ := configPath(NewRoot(nil)); p != filepath.Join(own, "config.yaml") {
		t.Fatalf("after the move: %s", p)
	}
	if s := engine.MigrateData(); s.Did != "" || s.Problem != "" {
		t.Fatalf("again: %+v", s)
	}
	// A former folder made again beside the app's (not the link): left alone, said.
	if err := os.Remove(former); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(former, 0o700)
	if s := engine.MigrateData(); s.Problem == "" || !strings.Contains(s.Problem, "left as it was") {
		t.Fatalf("both there: %+v", s)
	}
	if p, _ := configPath(NewRoot(nil)); p != filepath.Join(own, "config.yaml") {
		t.Fatalf("both there, the app uses %s", p)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // no read-only folder to make (root writes anywhere)
	}
	// The move fails (the former folder's parent is read-only): it's used where it is.
	_ = os.RemoveAll(own)
	_ = os.Chmod(configDir, 0o500)
	t.Cleanup(func() { _ = os.Chmod(configDir, 0o700) })
	if s := engine.MigrateData(); s.Problem == "" || !strings.Contains(s.Problem, "used where it is") {
		t.Fatalf("a failed move: %+v", s)
	}
	if p, _ := configPath(NewRoot(nil)); p != filepath.Join(former, "config.yaml") {
		t.Fatalf("after a failed move: %s", p)
	}
}
