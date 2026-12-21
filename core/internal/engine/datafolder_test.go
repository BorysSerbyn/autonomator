//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestARunNamesTheDataFolderOnlyWhenWhatCantBeSavedChanges(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "p", "autonomator.schedule: \"0 * * * *\"\nautonomator.outcome: {done: It went., nothingToDo: []}\n")
	folder := filepath.Join(a.Layout.History(), "p")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	var woken [][]string
	a.graph.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		woken = append(woken, changed)
		return nil
	}, nil, nil)
	ran := func() {
		now := time.Now()
		if err := a.graph.loop.apply(&ranRun{Name: "p", Entry: history.Entry{Run: runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSuccess}}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	ran()
	ran()
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	ran()
	ran()
	folderKey := a.graph.dataFolder().Key()
	if want := [][]string{{folderKey}, nil, {folderKey}, nil}; !reflect.DeepEqual(woken, want) {
		t.Fatalf("woken: %q, want %q", woken, want)
	}
}
