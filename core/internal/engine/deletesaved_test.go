package engine_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestADeleteWhoseStateCantBeSavedSaysWhatItDeleted(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	x, err := a.InstalledAutomation("standup")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetEnabled(x, false); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(a.Layout.State()), os.Mkdir(a.Layout.State(), 0o700)); err != nil {
		t.Fatal(err)
	}
	_, err = a.Delete(engine.Hooks, "standup")
	if err == nil || !strings.HasPrefix(err.Error(), "deleted "+x.Path()+", but what it changed isn't saved: ") {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(x.Path()); !os.IsNotExist(err) {
		t.Fatalf("its file: %v", err)
	}
	if cfg, _ := os.ReadFile(a.Layout.Config()); strings.Contains(string(cfg), "standup") {
		t.Fatalf("its settings stayed: %s", cfg)
	}
}
