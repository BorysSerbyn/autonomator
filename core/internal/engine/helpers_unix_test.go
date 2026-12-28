//go:build unix

package engine

import (
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
)

func judgingOnChange(t *testing.T, a *App) (judge func()) {
	t.Helper()
	if err := a.graph.begins(t.Context())(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.graph.hasHeardAll()
	return func() {
		t.Helper()
		until(t, "shown", func() bool { return !a.graph.disp.HasToWait(dispatch.Way{Turn: dispatch.Acting}) })
		for _, h := range a.graph.theApp().reporters {
			_ = ranOn(a.graph, h)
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
