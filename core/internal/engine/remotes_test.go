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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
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
	_ = g.runOwn(context.Background(), reach, reach.hook, d)
}

func TestARemoteThatCantBeReachedSaysWhyAndWhatToDo(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"homelab", "nas", "pi"} {
		if err := config.SetRemote(a.Layout.Config(), name, config.RemoteCore{Destination: "me@" + name, Command: "autono"}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	g := newGraph().readSaved(reloaded(t, a))
	_ = g.reload()
	heard := func(name string, h remote.Heard) {
		raw, _ := json.Marshal(h)
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		hearOn(g, g.remoteNode(name), occurrence.Observed{ID: "1", Type: h.Type, Data: data, At: now})
	}
	heard("homelab", remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "timed out"})
	heard("nas", remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "me@nas: Permission denied (publickey).", RefusedWithoutAgent: true})
	heard("pi", remote.Heard{Message: remote.Message{Type: "connected"}})
	heard("pi", remote.Heard{Message: remote.Message{Type: "status", Status: &runstatus.Status{Health: runstatus.HealthOK}}})
	reasons := judgedOn(t, reloaded(t, a), g, now).Reasons
	if !slices.ContainsFunc(reasons, func(r runstatus.Reason) bool {
		return strings.HasPrefix(r.Text, "can't reach homelab (since ") && strings.HasSuffix(r.Text, "): timed out") &&
			strings.HasPrefix(r.Fix, "run `ssh me@homelab` yourself")
	}) || !slices.ContainsFunc(reasons, func(r runstatus.Reason) bool {
		return strings.HasSuffix(r.Text, "): me@nas: Permission denied (publickey).") && strings.HasPrefix(r.Fix, "the daemon has no SSH agent")
	}) || slices.ContainsFunc(reasons, func(r runstatus.Reason) bool { return r.Remote == "pi" || strings.Contains(r.Text, " pi") }) {
		t.Fatalf("%+v", reasons)
	}
}

func TestARemotesRunHoldsNothingItHasToTell(t *testing.T) {
	a := testApp(t)
	if err := config.SetRemote(a.Layout.Config(), "homelab", config.RemoteCore{Destination: "me@homelab", Command: "autono"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	g := newGraph().readSaved(reloaded(t, a))
	_ = g.reload()
	g.sensed.Store(true)
	heard := func(h remote.Heard) *runstatus.Status {
		raw, _ := json.Marshal(h)
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		hearOn(g, g.remoteNode("homelab"), occurrence.Observed{ID: "1", Type: h.Type, Data: data, At: now})
		_ = g.reload()
		s, err := g.status(now, StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	node := func(s *runstatus.Status) runstatus.Node {
		return s.Nodes[slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == "remote:homelab" })]
	}
	heard(remote.Heard{Message: remote.Message{Type: "connected"}})
	heard(remote.Heard{Message: remote.Message{Type: "rows", Rows: map[string]json.RawMessage{"automations": json.RawMessage(`[{"name":"nightly","enabled":true,"running":true}]`)}}})
	s := heard(remote.Heard{Message: remote.Message{Type: "status", Status: &runstatus.Status{Nodes: []runstatus.Node{{Key: "core",
		Status: runstatus.NodeStatus{Health: runstatus.HealthError}, ProblemsBelow: []runstatus.Reason{{Text: "its plugin broke", Health: runstatus.HealthError}}}}}}})
	if n := node(s); !s.Busy || n.Held || s.Nodes[0].Held || len(n.Problems) == 0 {
		t.Fatalf("a run going on the remote: busy %v, the remote %+v, the app held %v", s.Busy, n, s.Nodes[0].Held)
	}
	was := s
	s = heard(remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "timed out"})
	if n := node(s); n.Held || !slices.ContainsFunc(reporters.Logged(runstatus.SnapshotOf(was), runstatus.SnapshotOf(s)), func(line string) bool { return strings.Contains(line, "can't reach homelab") }) {
		t.Fatalf("unreachable mid-run, it's told at once: %+v", n)
	}
}
