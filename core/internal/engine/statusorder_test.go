package engine_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAStateFileThatCantBeReadHeadsTheStatusAboveWhatItLeftUntrusted(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	stop := enginetest.Daemon(t, cfg)
	enginetest.AddProgram(t, a, "p", "executable: ./prog\nwrites: false\n", "true\n", true)
	stop()
	if err := os.WriteFile(a.Layout.StateOf("automation:p"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	enginetest.Daemon(t, cfg)
	s, err := a.Status(context.Background(), engine.StatusQuery{Detail: runstatus.DetailAll})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Reaching()) < 2 || !strings.HasPrefix(s.Reaching()[0].Text, "state/automations/p.json couldn't be read") {
		t.Fatalf("%+v", s.Reaching())
	}
}
