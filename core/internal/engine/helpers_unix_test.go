//go:build unix

package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func judgingOnChange(t *testing.T, a *App) {
	t.Helper()
	g, judged := a.graph, newJudging(a.graph, nil)
	g.judged = judged
	var reacting atomic.Bool
	g.loop.onEachChange(func(changed []string, same bool) func(context.Context) error {
		ran := g.holdingAfter(changed, same)
		if !reacting.CompareAndSwap(false, true) {
			return ran
		}
		defer reacting.Store(false)
		if err := judged.judge(); err != nil {
			t.Error(err)
			return ran
		}
		for _, h := range g.ownHooks() {
			if *h.flow == reporting {
				_ = g.runOwn(context.Background(), h, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.OnEvent, time.Now())})
			}
		}
		return ran
	}, func(context.Context) error { return nil }, (&daemon{live: g}).act)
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
