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

func readGapsAt(t testing.TB, a *App, now time.Time) {
	t.Helper()
	loaded(a)
	all, _, err := a.Runnables()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range all {
		if err := a.findGaps(x, true, now); err != nil {
			t.Fatal(err)
		}
	}
}

func judgingOnChange(t *testing.T, a *App) {
	t.Helper()
	var reacting atomic.Bool
	a.graph.onEachChange(func([]string, bool) {
		if !reacting.CompareAndSwap(false, true) {
			return
		}
		defer reacting.Store(false)
		now := time.Now()
		g := a.graph
		if _, err := g.status(now, StatusQuery{}); err != nil {
			t.Error(err)
			return
		}
		s, err := g.status(now, StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Error(err)
			return
		}
		var data map[string]any
		if raw, err := json.Marshal(s); err != nil || json.Unmarshal(raw, &data) != nil {
			t.Errorf("the status isn't an event's data: %v", err)
			return
		}
		heard := occurrence.Observed{ID: now.String(), Type: "status", At: now, Data: data}
		for _, r := range installed[*statusReactor](g) {
			r.hook.action().Run(context.Background(), a, dispatch.Due{Occurrence: occurrence.Of(r.hook.Name, occurrence.OnEvent, heard)}, func(runstatus.Run) {})
		}
	}, nil, nil)
}

func signInsRead(a *App) {
	g := loaded(a)
	for _, n := range allKept[*SignIn](g) {
		_ = readSignIn(context.Background(), a, n)
	}
}

func viewOf(t testing.TB, a *App, x *Automation) HookFacts {
	t.Helper()
	vs, err := a.HookViews(x.Name())
	if err != nil || len(vs) != 1 {
		t.Fatalf("%s's view: %v, %+v", x.Name(), err, vs)
	}
	return vs[0]
}

func reviewOf(t testing.TB, a *App, x *Automation, r *TrustReview) HookFacts {
	t.Helper()
	return ok(x.ReviewView(a, r))(t)
}
