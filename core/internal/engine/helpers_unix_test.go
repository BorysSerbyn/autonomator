//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func judgingOnChange(t *testing.T, a *App) {
	t.Helper()
	var reacting atomic.Bool
	a.graph.loop.onEachChange(func(changed []string, same bool) func(context.Context) error {
		ran := a.graph.holdingAfter(changed, same)
		if !reacting.CompareAndSwap(false, true) {
			return ran
		}
		defer reacting.Store(false)
		now := time.Now()
		g := a.graph
		if _, err := g.snapshot(now, StatusQuery{}); err != nil {
			t.Error(err)
			return ran
		}
		s, err := g.snapshot(now, StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Error(err)
			return ran
		}
		var data map[string]any
		if raw, err := json.Marshal(statusChange{Is: s}); err != nil || json.Unmarshal(raw, &data) != nil {
			t.Errorf("the status isn't an event's data: %v", err)
			return ran
		}
		heard := occurrence.Observed{ID: now.String(), Type: "status", At: now, Data: data}
		for _, h := range g.ownHooks() {
			if *h.flow == reporting {
				_ = g.runOwn(context.Background(), h, dispatch.Due{Occurrence: occurrence.Of(h.Name, occurrence.OnEvent, heard)})
			}
		}
		return ran
	}, func(context.Context) error { return nil }, (&daemon{live: a.graph}).act)
}

func signInsRead(a *App) {
	g := loaded(a)
	for _, n := range allKept[*SignIn](g) {
		ms, _ := n.read(context.Background(), a, dispatch.Due{})
		_ = g.loop.apply(ms...)
	}
}

func viewOf(t testing.TB, a *App, x *automationDefinition) HookFacts {
	t.Helper()
	return ok(a.HookView(x.Name()))(t)
}

func reviewed(t testing.TB, a *App, x *automationDefinition, r *TrustReview) HookFacts {
	t.Helper()
	return ok(a.ReviewView(x.Name(), r))(t)
}
