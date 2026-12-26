package remote

import (
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func TestARemotesFile(t *testing.T) {
	dir := Dir(t.TempDir())
	if err := Write(dir, "nas", Address{"me@nas", product.Command}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(Path(dir, "nas")); string(raw) != "destination: me@nas\n" {
		t.Errorf("%q", raw)
	}
	if err := os.WriteFile(Path(dir, "nas"), []byte("# in the cupboard\nname: nas\ndescription: My files\ndestination: me@nas\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	moved := Address{"me@fe80::1%eth0", "~/bin/autono"}
	if err := Write(dir, "nas", moved); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(Path(dir, "nas")); !strings.HasPrefix(string(raw), "# in the cupboard\n") {
		t.Errorf("comment lost: %q", raw)
	}
	if d, err := ReadIn(dir, "nas"); err != nil || d.Address != moved || d.Description() != "My files" {
		t.Errorf("%+v %v", d, err)
	}
	if err := os.WriteFile(Path(dir, "nas"), []byte("destination: me@nas\nport: 22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, "nas", moved); err != nil {
		t.Fatal(err)
	}
	if d, err := ReadIn(dir, "nas"); err != nil || d.Address != moved {
		t.Errorf("written over one that didn't load: %+v %v", d, err)
	}
	for name, a := range map[string]Address{
		"a:b": {"h", "autono"}, "option": {"-oProxyCommand=evil", "autono"}, "space": {"me@host -oProxyCommand=x", "autono"},
		"control": {"me@host\n", "autono"}, "shell": {"$(evil)", "autono"}, "no-command": {"me@host", " "},
	} {
		if err := Write(dir, name, a); err == nil {
			t.Errorf("saved %s: %+v", name, a)
		}
	}
}
