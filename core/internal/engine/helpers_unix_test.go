//go:build unix

package engine

import (
	"slices"
	"testing"
)

func judgingOnChange(t *testing.T, a *App) (judge func()) {
	t.Helper()
	g := a.graph
	judged := newJudging(g, nil)
	g.judged, judged.status.says = judged, g.pushed
	g.worksOutTheStatusBy(judged.judge)
	if err := g.run(t.Context(), g.subscribedTo(string(theStatus)).keeper); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := g.disp.Awaiting(statusChanged())(t.Context()); err != nil {
			t.Error(err)
		}
		for _, h := range g.appHooks() {
			if slices.ContainsFunc(h.on(), func(on trigger) bool { return on.stream == string(theStatus) }) {
				_ = g.disp.OnceIdle(t.Context(), h.Name())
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
