package engine_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAnMCPEndpointThatCantServeIsAnError(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	enginetest.RunDaemon(t, a.Layout.Config(), func(context.Context) (func(), error) {
		return nil, errors.New("no port is free")
	})
	s, err := a.Status(context.Background(), engine.StatusQuery{Detail: runstatus.DetailAll})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range s.Reaching() {
		if strings.Contains(r.Text, "can't serve MCP: no port is free") && r.Health == runstatus.HealthError {
			return
		}
	}
	t.Fatalf("no error saying MCP isn't served: %+v", s.Reaching())
}
