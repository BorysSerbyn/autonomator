package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestWhatAPluginFileMaySay(t *testing.T) {
	for what, c := range map[string]struct{ source, wrong string }{
		"a url":                        {"url: https://x/mcp\nscopes: [read]\n", ""},
		"a command on PATH":            {"command: npx\nargs: [-y, some-server]\ndescription: Notes\n", ""},
		"an account":                   {"accountOf: other\ndescription: Work\n", ""},
		"an account with its own url":  {"accountOf: other\nurl: https://x/mcp\n", "only name and description"},
		"an account of itself":         {"accountOf: mine\n", "another plugin"},
		"a command outside the folder": {"command: ../elsewhere/server\n", "outside the folder"},
		"an unknown key":               {"command: x\nenvSecrets: {A: b}\n", "envSecrets"},
		"an unknown permission":        {"command: x\npermissions: [keyboard]\n", `unknown permission "keyboard"`},
		"another name":                 {"name: other\ncommand: x\n", "names it"},
		"neither command nor url":      {"description: Nothing\n", "command or url"},
	} {
		_, err := Parse("mine", "plugins/mine/"+File, c.source)
		if c.wrong == "" && err != nil || c.wrong != "" && (err == nil || !strings.Contains(err.Error(), c.wrong)) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func TestAPluginRunsOnlyTheFilesItWasReadWith(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "notes")
	if err := os.MkdirAll(filepath.Join(folder, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	server, real, notes := filepath.Join(folder, "server.py"), filepath.Join(folder, "src", "real.py"), filepath.Join(folder, "notes.db")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(to string) {
		t.Helper()
		_ = os.Remove(server)
		if err := os.Symlink(to, server); err != nil {
			t.Skip(err)
		}
	}
	write(filepath.Join(folder, File), "command: python3\nargs: [server.py, --cache, cache, --db, notes.db]\n")
	write(real, "print()\n")
	write(filepath.Join(folder, "src", "other.py"), "print('other')\n")
	write(notes, "")
	link("src/real.py")
	d, err := ReadIn(dir, "notes")
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Plugin(nil)
	if err != nil || p.Spec.Dir != folder || len(p.Files) != 1 || p.Files[server] == "" {
		t.Fatalf("%+v %v", p, err)
	}
	set := &Set{Listed: listed([]Plugin{p}), Secrets: secrets.NewMemory()}
	onDisk := func() string {
		t.Helper()
		there, err := OnDisk(dir, "notes")
		if err != nil {
			t.Fatal(err)
		}
		return there
	}
	was := onDisk()
	runs := func(what string, does bool) {
		t.Helper()
		_, err := set.resolved("notes")
		if does != (err == nil) || !does && !strings.Contains(err.Error(), "isn't what you trusted") {
			t.Fatalf("%s: %v", what, err)
		}
		if does != (onDisk() == was) {
			t.Fatalf("%s: looks changed: %v, want %v", what, does, !does)
		}
	}
	write(notes, "a note")
	runs("its data changed", true)
	link("src/other.py")
	runs("its script leads to another file", false)
	link("/bin/sh")
	runs("its script leads out of the folder", false)
	link("src/real.py")
	runs("its script is back", true)
	write(real, "print('changed')\n")
	runs("its script changed", false)
}
