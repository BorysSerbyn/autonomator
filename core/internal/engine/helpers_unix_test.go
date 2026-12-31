//go:build unix

package engine

import (
	"slices"
	"testing"
)

func judgingOnChange(t *testing.T, a *App) (judge func()) {
	t.Helper()
	if err := a.graph.begins(t.Context())(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.graph.hasHeardAll()
	return func() {
		t.Helper()
		if err := a.graph.run(t.Context(), append(slices.Clone(a.graph.theApp().hearPipes), a.graph.notifyTool().hearPipes...)...); err != nil {
			t.Error(err)
		}
	}
}

func signInsRead(a *App) {
	g := loaded(a)
	for n := range all[*SignIn](g) {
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
