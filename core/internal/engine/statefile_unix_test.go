//go:build unix

package engine_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestDeletingItsStateFileWhileTheDaemonRunsChangesNothing(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	stop := enginetest.Daemon(t, a.Layout.Config())
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\nschedule: \"0 2 * * *\"\n", "true\n", true)
	file := a.Layout.StateOf("automation:backup")
	savedTrust := func() bool {
		b, err := os.ReadFile(file)
		return err == nil && strings.Contains(string(b), `"trust"`)
	}
	within := func(what string) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !savedTrust(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: not within 10 s", what)
			}
		}
	}
	within("its state file holds the trust")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	s, err := a.Status(context.Background(), engine.StatusQuery{Detail: runstatus.DetailAll})
	if err != nil {
		t.Fatal(err)
	}
	if h := s.Nodes[slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == "automation:backup" })]; h.Status.Health != runstatus.HealthOK {
		t.Fatalf("its trust went with the file: %+v", h)
	}
	stop()
	if !savedTrust() {
		t.Fatal("a clean stop didn't write it")
	}
}
