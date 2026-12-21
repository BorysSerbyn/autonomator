package keeper_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/keeper"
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

func TestCoresAreKept(t *testing.T) {
	paths := config.Paths{State: t.TempDir()}
	fake := fakeserve.New()
	remotes := map[string]config.Remote{"homelab": {Destination: "homelab", Command: "autono"}}
	changed := make(chan keeper.Core, 100)
	k := keeper.New(paths, remotes, func(config.Remote) serve.Transport { return fake }, func(c keeper.Core) { changed <- c })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { k.Run(ctx); close(done) }()
	eventually(t, "rows published", func() bool {
		c, _ := k.Core("homelab")
		return c.State == serve.Connected && len(c.Hooks) == 2 && c.Status != nil
	})
	c, _ := k.Core("homelab")
	if c.Status.Nodes[0].Status.Health != "attention" || c.Hooks[1].Section != "hooks" || c.Hooks[1].On == nil || c.Hooks[1].On.Stream != "cal" || c.Hello.Version != "6.1.0" || c.LastSeen == nil {
		t.Fatalf("%+v", c)
	}
	fake.Send(wire.Message{Type: "status", Status: &wire.RunStatus{Nodes: []wire.RunStatusNode{{Key: "core", Status: wire.RunStatusNodeStatus{Health: "ok", Idling: true}}}}})
	eventually(t, "the new status", func() bool { c, _ := k.Core("homelab"); return c.Status.Nodes[0].Status.Health == "ok" })
	var runs wire.RunsPage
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
	if kept.Status.Nodes[0].Status.Health != "ok" || len(kept.Hooks) != 2 {
		t.Fatalf("kept %+v", kept)
	}
	fake.Set(func(s *fakeserve.Serve) { s.Unreachable = context.DeadlineExceeded })
	k = keeper.New(paths, remotes, func(config.Remote) serve.Transport { return fake }, nil)
	c, _ = k.Core("homelab")
	if c.State != serve.Unreachable || c.Status.Nodes[0].Status.Health != "ok" || c.LastSeen == nil {
		t.Fatalf("offline %+v", c)
	}
	if err := k.Ask(context.Background(), "homelab", "runs", nil, &runs); err != serve.ErrUnreachable {
		t.Fatalf("asked offline: %v", err)
	}
	if err := keeper.Forget(paths, "homelab"); err != nil || keeper.Load(paths, "homelab").Status != nil {
		t.Fatal("not forgotten")
	}
}

func TestWhatWasKeptOnAnotherProtocolIsDropped(t *testing.T) {
	for _, c := range []struct {
		name     string
		protocol int
		kept     bool
	}{{"this protocol", serve.Protocol, true}, {"an older one", 1, false}} {
		t.Run(c.name, func(t *testing.T) {
			paths := config.Paths{State: t.TempDir()}
			core := keeper.Core{Name: "homelab", State: serve.Unreachable, Hello: &serve.Hello{App: "Autonomator", Protocol: c.protocol},
				Status: &wire.RunStatus{Nodes: []wire.RunStatusNode{{Key: "core", Status: wire.RunStatusNodeStatus{Health: "ok", Idling: true}}}}, Hooks: []wire.HookView{{RunStatusEntry: wire.RunStatusEntry{Name: "standup"}}}}
			b, err := json.Marshal(core)
			if err != nil {
				t.Fatal(err)
			}
			if err := config.WriteFile(paths.Kept("homelab"), b, 0o600); err != nil {
				t.Fatal(err)
			}
			got := keeper.Load(paths, "homelab")
			if (got.Status != nil && len(got.Hooks) == 1) != c.kept || (got.Status == nil && got.Hooks == nil) == c.kept {
				t.Fatalf("%+v", got)
			}
		})
	}
}
