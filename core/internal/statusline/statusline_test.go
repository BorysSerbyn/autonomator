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

func TestTheAppsOwnCommandIsKnownHoweverItsWritten(t *testing.T) {
	f, mine := format(""), `{"command":"printf mine","padding":0}`
	entry := func(command string) json.RawMessage {
		b, _ := json.Marshal(map[string]string{"command": command})
		return b
	}
	text := carrying([]byte(mine))
	for _, command := range []string{
		"autono usage statusline --wraps " + text, " 'C:\\a b\\autono.exe'  usage statusline  --wraps=" + text + " ",
		`"/x y/autono" --config "/a \"b\"/c.yaml" usage statusline --wraps '` + text + `'`, `'it'\''s'/autono usage statusline --config /c --wraps ` + text,
		"LANG=C $HOME/bin/autono usage statusline --wraps " + text + " --config '/a b'",
	} {
		if is := f.mine(entry(command)); string(is) != mine {
			t.Errorf("%s: %s", command, is)
		}
		if is := f.mine(entry("autono usage statusline --wraps " + carrying(entry(command)))); string(is) != mine {
			t.Errorf("nested: %s: %s", command, is)
		}
	}
	for _, command := range []string{"autono usage statusline", "autono usage statusline --wraps ", "autono usage statusline --wraps not-json"} {
		if is := f.mine(entry(command)); is != nil {
			t.Errorf("%s: %s", command, is)
		}
	}
	for _, command := range []string{"printf mine", "", "autono usage statusline | cat", "date; autono usage statusline", "autono usage statusline install", "echo $(autono usage statusline)", "autono usage statusline --wraps " + text + " | cat"} {
		if is := f.mine(entry(command)); !bytes.Equal(is, entry(command)) {
			t.Errorf("mine: %s: %s", command, is)
		}
	}
}

func TestALinkedSettingsFileStaysALink(t *testing.T) {
	for name, there := range map[string]bool{"to a file": true, "to one that isn't there yet": false} {
		for _, relative := range []bool{true, false} {
			dir := t.TempDir()
			link, file := filepath.Join(dir, "settings.json"), filepath.Join(dir, "dotfiles", "claude.json")
			to := file
			if relative {
				to = filepath.Join("dotfiles", "claude.json")
			}
			if err := os.Symlink(to, link); err != nil {
				t.Skip(err)
			}
			if there {
				_ = os.Mkdir(filepath.Dir(file), 0o700)
				_ = os.WriteFile(file, []byte(`{"model": "opus"}`), 0o600)
			}
			if err := Install(format(link), "autono"); err != nil {
				t.Fatal(err)
			}
			if is, err := os.Readlink(link); err != nil || is != to {
				t.Errorf("%s: the link is now %q (%v)", name, is, err)
			}
			if is, _ := Installed(format(file)); !is {
				t.Errorf("%s: not written there", name)
			}
		}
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
