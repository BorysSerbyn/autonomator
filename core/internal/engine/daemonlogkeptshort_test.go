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
	if keepsShort(path, nil)(nil).job != nil {
		t.Fatal("cut while it's short")
	}
	if err := os.Truncate(path, DaemonLogCap+1); err != nil {
		t.Fatal(err)
	}
	cut := keepsShort(path, nil)(nil)
	if cut.job == nil {
		t.Fatal("not cut past its cap")
	}
	if _, err := cut.putOut(t.Context(), testApp(t).graph); err != nil {
		t.Fatal(err)
	}
	if now, before := size(path), size(path+".1"); now != 0 || before != DaemonLogCap+1 || keepsShort(path, nil)(nil).job != nil {
		t.Fatalf("once cut: %d now, %d before", now, before)
	}
}
