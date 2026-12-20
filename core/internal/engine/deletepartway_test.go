package engine_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestDeleteStopsWhereItsTrustCantBeForgotten(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	if _, err := a.Memories().Add("standup", "a note"); err != nil {
		t.Fatal(err)
	}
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
	d, err := a.Delete(store.Writers(), engine.Hooks, "standup")
	if err == nil || !strings.HasPrefix(err.Error(), "deleted "+d.Path+", but not its trust: ") {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := os.Stat(d.Path); !os.IsNotExist(err) {
		t.Fatalf("its file: %v", err)
	}
	if cfg, _ := os.ReadFile(a.Layout.Config()); strings.Contains(string(cfg), "standup") {
		t.Fatalf("its settings stayed: %s", cfg)
	}
	if ms, _ := a.Memories().List("standup"); len(ms) != 1 {
		t.Fatalf("its memories went before its trust: %+v", ms)
	}
}
