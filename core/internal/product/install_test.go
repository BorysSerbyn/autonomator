package product

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallKindIsReadFromInstallEnv(t *testing.T) {
	for env, want := range map[string]string{
		"OS=linux\nNAME=\"Acme\"\nINSTALL_KIND=server\n": "server",
		"OS=linux\nINSTALL_KIND=\"server\"\n":            "server",
		"OS=linux\nINSTALL_KIND=desktop\n":               "desktop",
		"OS=linux\n":                                     "",
	} {
		path := filepath.Join(t.TempDir(), "install.env")
		if err := os.WriteFile(path, []byte(env), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := installKind(path); got != want {
			t.Errorf("installKind = %q for %q", got, env)
		}
	}
	if got := installKind(filepath.Join(t.TempDir(), "none")); got != "" {
		t.Errorf("installKind of no file = %q", got)
	}
}
