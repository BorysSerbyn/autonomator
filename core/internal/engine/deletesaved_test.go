package engine_test

import (
	"errors"
	"io/fs"
	"os"
	"strings"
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
		err := errors.Join(os.Remove(a.Layout.State()), os.Mkdir(a.Layout.State(), 0o700))
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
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
