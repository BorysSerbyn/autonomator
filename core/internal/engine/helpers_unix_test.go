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
		if _, err := g.status(now, StatusQuery{}); err != nil {
			t.Error(err)
			return ran
		}
		s, err := g.status(now, StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Error(err)
			return ran
		}
		var data map[string]any
		if raw, err := json.Marshal(statusChange{Is: runstatus.SnapshotOf(s)}); err != nil || json.Unmarshal(raw, &data) != nil {
			t.Errorf("the status isn't an event's data: %v", err)
			return ran
		}
		heard := occurrence.Observed{ID: now.String(), Type: "status", At: now, Data: data}
		for _, c := range installed[AppComponent](g) {
			if c.Flow() == reporting {
				h := c.ownHooks()[0]
				_ = g.runOwn(context.Background(), c, h, dispatch.Due{Occurrence: occurrence.Of(h.Name, occurrence.OnEvent, heard)})
			}
		}
		return ran
	}, func(context.Context) error { return a.graph.reload() }, (&daemon{live: a.graph}).act)
}

func signInsRead(a *App) {
	g := loaded(a)
	for _, n := range allKept[*SignIn](g) {
		if m, _ := readSignIn(context.Background(), a, n, false); m != nil {
			_ = g.loop.apply(m)
		}
	}
}

func viewOf(t testing.TB, a *App, x *automationInstallation) HookFacts {
	t.Helper()
	vs, err := a.HookViews(x.Name())
	if err != nil || len(vs) != 1 {
		t.Fatalf("%s's view: %v, %+v", x.Name(), err, vs)
	}
	return vs[0]
}

func reviewOf(t testing.TB, a *App, x *automationInstallation, r *TrustReview) HookFacts {
	t.Helper()
	return ok(a.ReviewView(x.Name(), r))(t)
}
