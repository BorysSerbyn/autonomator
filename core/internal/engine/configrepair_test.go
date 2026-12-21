package engine_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAConfigBrokenAtStartAndMendedByHandClearsWithinSeconds(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	good, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("settings: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	enginetest.Daemon(t, cfg)
	health := func() (runstatus.Health, []runstatus.Reason) {
		s, err := a.Status(context.Background(), engine.StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Fatal(err)
		}
		return s.Head().Status.Health, s.Reaching()
	}
	if h, _ := health(); h != runstatus.HealthError {
		t.Fatalf("a broken config is %s", h)
	}
	if err := os.WriteFile(cfg, good, 0o600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		h, reasons := health()
		if h != runstatus.HealthError {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("mended by hand 15 s ago, still: %+v", reasons)
		}
	}
}
