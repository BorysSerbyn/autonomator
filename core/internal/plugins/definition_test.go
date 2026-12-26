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
	server := filepath.Join(folder, "src", "server.py")
	for path, text := range map[string]string{filepath.Join(folder, File): "command: python3\nargs: [src/server.py, --cache, cache]\n", server: "print()\n"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := ReadIn(dir, "notes")
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Plugin(nil)
	if err != nil || p.Spec.Dir != folder || len(p.Files) != 1 || p.Files[server] == "" {
		t.Fatalf("%+v %v", p, err)
	}
	set := &Set{Listed: listed([]Plugin{p}), Secrets: secrets.NewMemory()}
	if _, err := set.resolved("notes"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(server, []byte("print('other')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := set.resolved("notes"); err == nil || !strings.Contains(err.Error(), "isn't the one you trusted") {
		t.Fatalf("ran a changed file: %v", err)
	}
}
