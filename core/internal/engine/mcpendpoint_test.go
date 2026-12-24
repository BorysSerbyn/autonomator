package engine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestMCPThatCantBeServedIsRedAndToldUntilItIs(t *testing.T) {
	engine.ServeMCPAgainSoon(t)
	a := enginetest.Fixture(t, nil, nil)
	var free atomic.Bool
	enginetest.RunDaemon(t, a.Layout.Config(), func(context.Context) (func(), error) {
		if free.Load() {
			return func() {}, nil
		}
		return nil, errors.New("no space left")
	})
	red := func() bool {
		s, err := a.Status(context.Background(), engine.StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool {
			return strings.Contains(r.Text, "can't serve MCP: no space left") && r.Health == runstatus.HealthError
		})
	}
	if !red() {
		t.Fatal("no error saying MCP isn't served")
	}
	enginetest.Notified(t, a, 1)
	free.Store(true)
	for deadline := time.Now().Add(5 * time.Second); red(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still red once it can be served")
		}
	}
	told := enginetest.Notified(t, a, 2).Notifications
	if len(told) != 2 || told[0].Title != "can't serve MCP: no space left" || told[1].Title != "MCP endpoint recovered" {
		t.Fatalf("told %+v", told)
	}
}
