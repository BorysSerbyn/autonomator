package engine_test

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestADeleteWhoseStateCantBeSavedIsDone(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	enginetest.Daemon(t, a.Layout.Config())
	x, err := a.InstalledAutomation("standup")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetEnabled(x.Store(), x.Name(), false); err != nil {
		t.Fatal(err)
	}
	for {
		err := errors.Join(os.RemoveAll(a.Layout.State()), os.WriteFile(a.Layout.State(), nil, 0o600))
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EISDIR) && !errors.Is(err, syscall.ENOTEMPTY) {
			t.Fatal(err)
		}
	}
	if _, err := a.Delete(engine.Hooks, "standup"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(x.Path()); !os.IsNotExist(err) {
		t.Fatalf("its file: %v", err)
	}
	if cfg, _ := os.ReadFile(a.Layout.Config()); strings.Contains(string(cfg), "standup") {
		t.Fatalf("its settings stayed: %s", cfg)
	}
}
