package statusline

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallKeepsMineAndRestoresIt(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	mine := `{
  "model": "opus",
  "statusLine": {
    "type": "command",
    "command": "bash ~/.claude/statusline-codeburn.sh",
    "refreshInterval": 60
  },
  "hooks": {}
}
`
	_ = os.WriteFile(settings, []byte(mine), 0o600)
	if err := Install(format(settings), "'/x/autono'"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(settings)
	got := string(b)
	if !strings.Contains(got, `"command": "'/x/autono' usage statusline --wraps `) || !strings.Contains(got, `"refreshInterval": 60`) {
		t.Errorf("installed:\n%s", got)
	}
	if strings.Index(got, `"model"`) > strings.Index(got, `"statusLine"`) || strings.Index(got, `"statusLine"`) > strings.Index(got, `"hooks"`) {
		t.Errorf("key order changed:\n%s", got)
	}
	if ok, _ := Installed(format(settings)); !ok {
		t.Error("not installed")
	}
	if orig := format(settings).WrappedNow(); orig != "bash ~/.claude/statusline-codeburn.sh" {
		t.Errorf("original %q", orig)
	}
	_ = Install(format(settings), "'/y/autono'")
	if orig := format(settings).WrappedNow(); orig != "bash ~/.claude/statusline-codeburn.sh" {
		t.Errorf("original after reinstall %q", orig)
	}
	if err := Uninstall(format(settings)); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(settings)
	if string(b) != mine {
		t.Errorf("not restored:\n%s", b)
	}
	if ok, _ := Installed(format(settings)); ok {
		t.Error("still installed")
	}
}

func TestInstallWithoutAStatusLine(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	if err := Install(format(settings), "autono"); err != nil {
		t.Fatal(err)
	}
	if orig := format(settings).WrappedNow(); orig != "" {
		t.Errorf("original %q", orig)
	}
	_ = Uninstall(format(settings))
	b, _ := os.ReadFile(settings)
	if strings.Contains(string(b), "statusLine") {
		t.Errorf("a status line was left:\n%s", b)
	}
}

func TestAnInstalledStatusLineCarriesTheOneKeptInAFile(t *testing.T) {
	settings, mine := filepath.Join(t.TempDir(), "settings.json"), `{"type":"command","command":"printf 'mine & \"yours\"'","padding":0}`
	was := `{"statusLine": {"type": "command", "command": "'/x/autono' usage statusline"}}`
	carry := func(kept string) bool {
		t.Helper()
		is, err := Carry(format(settings), []byte(kept))
		if err != nil {
			t.Fatal(err)
		}
		return is
	}
	_ = os.WriteFile(settings, []byte(`{"statusLine": `+mine+`}`), 0o600)
	if carry(`{"command":"another"}`) {
		t.Error("carried by a status line that isn't the app's")
	}
	_ = os.WriteFile(settings, []byte(was), 0o600)
	if !carry("null") || format(settings).WrappedNow() != "" {
		t.Error("none was kept, yet one is carried")
	}
	if !carry(mine) || !carry(`{"command":"another"}`) || format(settings).WrappedNow() != `printf 'mine & "yours"'` {
		t.Errorf("carried: %q", format(settings).WrappedNow())
	}
	if err := Uninstall(format(settings)); err != nil {
		t.Fatal(err)
	}
	if back, _ := statusLineOf(format(settings)); compact(t, back) != mine {
		t.Errorf("put back:\n%s", back)
	}
}

func compact(t *testing.T, entry []byte) string {
	t.Helper()
	var b bytes.Buffer
	if err := json.Compact(&b, entry); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func format(settings string) Format {
	return Format{SettingsPath: settings, Key: "statusLine", Type: "command", TypeField: "type", CommandField: "command"}
}
