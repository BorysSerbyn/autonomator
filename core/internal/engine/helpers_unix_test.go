//go:build unix

package engine

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func judgingOnChange(t *testing.T, a *App) {
	t.Helper()
	g, judged := a.graph, newJudging(a.graph, nil)
	g.judged = judged
	answers := make(chan occurrence.Observed, 100)
	judged.status.says = func(_ string, ev occurrence.Observed) { answers <- ev }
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
		for len(answers) > 0 {
			ev := <-answers
			for _, h := range g.appHooks() {
				if occ, reached := reachedBy(h, aSignal, ev.Stream, []occurrence.Observed{ev}); reached {
					_ = h.Act(context.Background(), dispatch.Due{Occurrence: occ})
				}
			}
		}
		return ran
	}, nil)
}

func signInsRead(a *App) {
	g := loaded(a)
	for _, n := range all[*SignIn](g) {
		_ = sensedNow(a, n, n.read)
	}
}

func viewOf(t testing.TB, a *App, x *automationDefinition) HookFacts {
	t.Helper()
	return ok(asked(a).HookView(x.Name()))(t)
}

func reviewed(t testing.TB, a *App, x *automationDefinition, r *TrustReview) HookFacts {
	t.Helper()
	return ok(asked(a).ReviewView(x.Name(), r))(t)
}
