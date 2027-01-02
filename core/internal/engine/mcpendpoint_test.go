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
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestMCPThatCantBeServedIsRedAndToldUntilItIs(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	var free atomic.Bool
	enginetest.RunDaemon(t, a.Layout.Config(), func(ctx context.Context, servesAt func(url string)) error {
		if free.Load() {
			return enginetest.ServedMCP(ctx, servesAt)
		}
		return outside.NeverStarted(errors.New("no space left"))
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
	if enginetest.Notified(t, a, 1); !red() {
		t.Fatal("no error saying MCP isn't served")
	}
	free.Store(true)
	for deadline := time.Now().Add(10 * time.Second); red(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still red once it can be served")
		}
	}
	told := enginetest.Notified(t, a, 2).Notifications
	if len(told) != 2 || told[0].Title != "can't serve MCP: no space left" || told[1].Title != "MCP endpoint recovered" {
		t.Fatalf("told %+v", told)
	}
}

func TestMCPIsServedAgainOnceItsServerEnds(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	var served atomic.Int32
	breaking, breaks := context.WithCancel(t.Context())
	enginetest.RunDaemon(t, a.Layout.Config(), func(ctx context.Context, servesAt func(url string)) error {
		if served.Add(1) == 1 {
			ctx = breaking
		}
		return enginetest.ServedMCP(ctx, servesAt)
	})
	enginetest.FilesChanged(t, a)
	if n := served.Load(); n != 1 {
		t.Fatalf("served %d times while the first still serves", n)
	}
	breaks()
	for deadline := time.Now().Add(5 * time.Second); served.Load() != 2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("served %d times once the first ended", served.Load())
		}
	}
}
