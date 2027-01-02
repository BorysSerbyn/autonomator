package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheDaemonsLogIsCutOnceItsPastItsCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.log")
	size := func(path string) int64 { return ok(os.Stat(path))(t).Size() }
	writeFile(t, path, "a line\n")
	if !keepsShort(path, nil)().IsNone() {
		t.Fatal("cut while it's short")
	}
	if err := os.Truncate(path, DaemonLogCap+1); err != nil {
		t.Fatal(err)
	}
	cut := keepsShort(path, nil)()
	if cut.IsNone() {
		t.Fatal("not cut past its cap")
	}
	if err := testApp(t).graph.inside().Does(cut); err != nil {
		t.Fatal(err)
	}
	if now, before := size(path), size(path+".1"); now != 0 || before != DaemonLogCap+1 || !keepsShort(path, nil)().IsNone() {
		t.Fatalf("once cut: %d now, %d before", now, before)
	}
}
