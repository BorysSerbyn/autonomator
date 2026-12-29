package sysenv

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyAFolderThatsThereIsOne(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{dir: true, file: false, filepath.Join(dir, "gone"): false} {
		if is, err := IsAFolder(t.Context(), path); is != want || err != nil {
			t.Errorf("%s: %t, %v", path, is, err)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	for range 100 {
		if _, err := IsAFolder(ctx, dir); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}
