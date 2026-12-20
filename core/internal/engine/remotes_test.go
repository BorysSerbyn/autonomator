package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAuthorizedKeys(t *testing.T) {
	for _, c := range []struct{ executable, command, want string }{
		{"/home/me/.local/bin/autono", "autono", `restrict,command="/home/me/.local/bin/autono serve"`},
		{"/opt/my apps/autono", "autono", `restrict,command="'/opt/my apps/autono' serve"`},
		{`/opt/say"hi"/autono`, "autono", `restrict,command="'/opt/say\"hi\"/autono' serve"`},
		{`/opt/back\slash/autono`, "autono", `restrict,command="'/opt/back\slash/autono' serve"`},
		{"bin/autono", "~/bin/autono", `restrict,command="~/bin/autono serve"`},
		{"", "autono", `restrict,command="autono serve"`},
	} {
		if got := authorizedKeys(c.executable, c.command); got != c.want {
			t.Errorf("%q: %s, want %s", c.executable, got, c.want)
		}
	}
}

func hearOn(g *graph, n *remoteNode, evs ...occurrence.Observed) {
	reach, _ := known(g, &Sensor{component{hook: &Hook{Name: reachingPrefix + n.name}}})
	d := dispatch.Due{Occurrence: occurrence.Of(reach.Name(), occurrence.OnEvent, evs...)}
	_, _ = g.runOwn(context.Background(), reach, reach.hook, d)
}

func TestARemoteThatCantBeReachedSaysWhyAndHowToLook(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"homelab", "pi"} {
		if err := config.SetRemote(a.Layout.Config(), name, config.RemoteCore{Destination: "me@" + name, Command: "autono"}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	g := newGraph().readSaved(reloaded(t, a))
	_ = g.reload()
	noAgent := "no agent"
	g.remoteNode("homelab").agent.missing.Store(&stamped[string]{Value: noAgent, At: now})
	heard := func(name string, h remote.Heard) {
		raw, _ := json.Marshal(h)
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		hearOn(g, g.remoteNode(name), occurrence.Observed{ID: "1", Type: h.Type, Data: data, At: now})
	}
	heard("homelab", remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "timed out"})
	heard("pi", remote.Heard{Message: remote.Message{Type: "connected"}})
	heard("pi", remote.Heard{Message: remote.Message{Type: "status", Status: &runstatus.Status{Health: runstatus.HealthOK}}})
	reasons := judgedOn(t, reloaded(t, a), g, now).Reasons
	if !slices.ContainsFunc(reasons, func(r runstatus.Reason) bool {
		return strings.HasPrefix(r.Text, "can't reach homelab (since ") && strings.HasSuffix(r.Text, "): timed out") &&
			strings.HasPrefix(r.Fix, "no agent; run `ssh me@homelab` yourself")
	}) || slices.ContainsFunc(reasons, func(r runstatus.Reason) bool { return r.Remote == "pi" || strings.Contains(r.Text, " pi") }) {
		t.Fatalf("%+v", reasons)
	}
}

func TestTheSSHAgentIsReadOnceItsNodeIsNewThenOnlyWhenStale(t *testing.T) {
	a := testApp(t)
	g := loaded(a)
	if ms, _ := readSSHAgent(context.Background(), a, dispatch.Due{}); len(ms) != 0 {
		t.Fatal("read an agent no remote needs")
	}
	n := g.hold(&sshAgent{}).(*sshAgent)
	if ms, _ := readSSHAgent(context.Background(), a, dispatch.Due{}); len(ms) != 1 || g.loop.apply(ms...) != nil {
		t.Fatal("a new agent node isn't read at once")
	}
	if ms, _ := readSSHAgent(context.Background(), a, dispatch.Due{}); len(ms) != 0 {
		t.Fatal("read again while its reading is fresh")
	}
	n.missing.Store(&stamped[string]{At: time.Now().Add(-sshAgentEvery)})
	if ms, _ := readSSHAgent(context.Background(), a, dispatch.Due{}); len(ms) != 1 {
		t.Fatal("a stale reading isn't read again")
	}
}
