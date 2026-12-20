package engine_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestAStateFileThatCantBeReadHeadsTheStatusAboveWhatItLeftUntrusted(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	stop := enginetest.Daemon(t, cfg)
	enginetest.AddProgram(t, a, "p", "executable: ./prog\nwrites: false\n", "true\n", true)
	stop()
	if err := os.WriteFile(a.Layout.State(), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	enginetest.Daemon(t, cfg)
	s, err := a.Status(context.Background(), engine.StatusQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Reasons) < 2 || !strings.HasPrefix(s.Reasons[0].Text, "state.json couldn't be read") {
		t.Fatalf("%+v", s.Reasons)
	}
}
