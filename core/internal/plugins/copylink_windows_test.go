package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On Windows a symlink in a plugin's folder is copied as what it points to;
// one pointing at a folder holding it is refused, not copied without end.
func TestCopyLinkCopiesWhatItPointsTo(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "lib", "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "lib", "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("lib", filepath.Join(src, "alias")); err != nil {
		t.Skipf("making a symlink needs Developer Mode or an administrator: %v", err)
	}
	dst := filepath.Join(t.TempDir(), "copy")
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "alias", "a.txt")); err != nil || string(b) != "a" {
		t.Fatalf("the link's folder wasn't copied: %q, %v", b, err)
	}

	if err := os.Symlink("..", filepath.Join(src, "lib", "sub", "up")); err != nil {
		t.Fatal(err)
	}
	err := copyTree(src, filepath.Join(t.TempDir(), "copy"))
	if err == nil || !strings.Contains(err.Error(), "holding it") {
		t.Fatalf("a link to a folder holding it: %v", err)
	}
}
