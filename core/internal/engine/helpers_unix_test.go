//go:build unix

package engine

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func judgingOnChange(t *testing.T, a *App) (judge func()) {
	t.Helper()
	g := a.graph
	g.judged = newJudging(g, nil)
	if err := g.begins()(t.Context()); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := g.disp.Awaiting(t.Context(), statusChanged())(t.Context()); err != nil {
			t.Error(err)
		}
		for h := range g.hooks {
			if slices.ContainsFunc(h.on(), func(on trigger) bool { return on.stream == string(theStatus) }) {
				_ = g.disp.Awaiting(t.Context(), dispatch.Job{Why: occurrence.Of(h.Name(), occurrence.OnEvent)})(t.Context())
			}
		}
	}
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
