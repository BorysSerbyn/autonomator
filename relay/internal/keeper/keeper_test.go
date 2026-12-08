package keeper_test

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Each core's status and rows are kept in the state folder, and shown from
// there once it's offline, even after the relay restarts.
func TestCoresAreKept(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	serve := fakeserve.New()
	remotes := map[string]config.Remote{"homelab": {Destination: "homelab", Command: "autono"}}
	changed := make(chan keeper.Core, 100)
	k := keeper.New(paths, remotes, func(config.Remote) session.Transport { return serve }, func(c keeper.Core) { changed <- c })
	k.FetchDelay = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { k.Run(ctx); close(done) }()
	eventually(t, "rows fetched", func() bool {
		c, _ := k.Core("homelab")
		return c.State == session.Connected && len(c.Routines) == 1 && len(c.Hooks) == 1 && c.Status != nil
	})
	c, _ := k.Core("homelab")
	if c.Status.Health != "attention" || c.Status.Routines[0].Gaps != 1 || c.Hooks[0].On.Watcher != "cal" || c.Hello.Version != "6.1.0" || c.LastSeen == nil {
		t.Fatalf("%+v", c)
	}
	serve.Send(wire.Message{Type: "status", Status: &wire.Status{Health: "ok", Routines: []wire.RowStatus{{Name: "timesheet"}}}})
	eventually(t, "the new status", func() bool { c, _ := k.Core("homelab"); return c.Status.Health == "ok" })
	var runs wire.Runs
	if err := k.Ask(ctx, "homelab", "runs", map[string]any{"routine": "timesheet"}, &runs); err != nil || runs.Runs[0].Outcome != "success" {
		t.Fatalf("%+v %v", runs, err)
	}
	if err := k.Ask(ctx, "nas", "runs", nil, &runs); err != keeper.ErrNoCore {
		t.Fatalf("%v", err)
	}
	cancel()
	<-done
	if len(changed) == 0 {
		t.Error("no change heard")
	}

	kept := keeper.Load(paths, "homelab")
	if kept.Status.Health != "ok" || len(kept.Routines) != 1 {
		t.Fatalf("kept %+v", kept)
	}
	serve.Set(func(s *fakeserve.Serve) { s.Unreachable = context.DeadlineExceeded })
	k = keeper.New(paths, remotes, func(config.Remote) session.Transport { return serve }, nil)
	c, _ = k.Core("homelab")
	if c.State != session.Unreachable || c.Status.Health != "ok" || c.LastSeen == nil {
		t.Fatalf("offline %+v", c)
	}
	if err := k.Ask(context.Background(), "homelab", "runs", nil, &runs); err != session.ErrUnreachable {
		t.Fatalf("asked offline: %v", err)
	}
	if err := keeper.Forget(paths, "homelab"); err != nil || keeper.Load(paths, "homelab").Status != nil {
		t.Fatal("not forgotten")
	}
}
