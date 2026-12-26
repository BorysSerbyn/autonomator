package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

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
	h := n.ownHooks()[0]
	_ = g.runOwn(context.Background(), h, dispatch.Due{Occurrence: occurrence.Of(h.Name, occurrence.OnEvent, evs...)})
}

func TestARemoteThatCantBeReachedSaysWhyAndWhatToDo(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"homelab", "nas", "pi"} {
		if err := remote.Write(a.Layout.Remotes(), name, remote.Address{Destination: "me@" + name, Command: "autono"}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	g := reloaded(t, a).graph
	heard := func(name string, h remote.Heard) {
		raw, _ := json.Marshal(h)
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		hearOn(g, g.remoteNode(name), occurrence.Observed{ID: "1", Type: h.Type, Data: data, At: now})
	}
	heard("homelab", remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "timed out"})
	heard("nas", remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "me@nas: Permission denied (publickey).", RefusedWithoutAgent: true})
	heard("pi", remote.Heard{Message: remote.Message{Type: "connected"}})
	heard("pi", remote.Heard{Message: remote.Message{Type: "status", Status: &runstatus.Status{Nodes: []runstatus.Node{{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthOK, Idling: true}}}}}})
	reasons := judgedOn(t, reloaded(t, a), g, now).Reaching()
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
	if err := remote.Write(a.Layout.Remotes(), "homelab", remote.Address{Destination: "me@homelab", Command: "autono"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	g := reloaded(t, a).graph
	heard := func(h remote.Heard) *runstatus.Snapshot {
		raw, _ := json.Marshal(h)
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		hearOn(g, g.remoteNode("homelab"), occurrence.Observed{ID: "1", Type: h.Type, Data: data, At: now})
		_ = g.reload()
		s, err := g.snapshot(now, StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	node := func(s *runstatus.Snapshot) runstatus.Node {
		return s.Nodes[slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == "remote:homelab" })]
	}
	heard(remote.Heard{Message: remote.Message{Type: "connected"}})
	heard(remote.Heard{Message: remote.Message{Type: "rows", Rows: map[string]json.RawMessage{"automations": json.RawMessage(`[{"name":"nightly","enabled":true,"running":true}]`)}}})
	broke := runstatus.Reason{Text: "its plugin broke", Health: runstatus.HealthError, Node: "automation:nightly"}
	s := heard(remote.Heard{Message: remote.Message{Type: "status", Status: &runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthError}, ProblemsBelow: []runstatus.Reason{broke}, Below: []string{"automation:nightly"}},
		{Key: "automation:nightly", Name: "nightly", Status: runstatus.NodeStatus{Health: runstatus.HealthError}, Problems: []runstatus.Reason{broke}}}}}})
	if n := node(s); s.Head().Status.Idling || s.Held[n.Key] || s.Held["core"] || len(n.ProblemsBelow) == 0 || n.Status.Idling {
		t.Fatalf("a run going on the remote: busy %v, the remote %+v, the app held %v", !s.Head().Status.Idling, n, s.Held["core"])
	}
	was := s
	s = heard(remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "timed out"})
	if n := node(s); s.Held[n.Key] || !slices.ContainsFunc(reporters.Logged(was, s), func(line string) bool { return strings.Contains(line, "can't reach homelab") }) {
		t.Fatalf("unreachable mid-run, it's told at once: %+v", n)
	}
}

func TestARemotesTreeIsBelowItAsItsCoreJudgedIt(t *testing.T) {
	a := testApp(t)
	if err := remote.Write(a.Layout.Remotes(), "homelab", remote.Address{Destination: "me@homelab", Command: "autono"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	g := reloaded(t, a).graph
	heard := func(h remote.Heard) *runstatus.Snapshot {
		raw, _ := json.Marshal(h)
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		hearOn(g, g.remoteNode("homelab"), occurrence.Observed{ID: "1", Type: h.Type, Data: data, At: now})
		_ = g.reload()
		return ok(g.snapshot(now, StatusQuery{Detail: runstatus.DetailAll}))(t)
	}
	node := func(s *runstatus.Snapshot, key string) *runstatus.Node {
		if i := slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == key }); i >= 0 {
			return &s.Nodes[i]
		}
		return nil
	}
	broke := runstatus.Reason{Text: "gmail can't be reached", Health: runstatus.HealthError, Node: "plugin:gmail"}
	broke.Action = "show-setup"
	trust := runstatus.Reason{Text: "digest isn't trusted", Health: runstatus.HealthError, Node: "automation:digest"}
	unread := runstatus.Reason{Text: "can't read the latest release", Health: runstatus.HealthAttention, Target: runstatus.Target{Action: "show-updates"}}
	slow := runstatus.Reason{Text: "digest is slow", Health: runstatus.HealthAttention, Node: "automation:digest"}
	heard(remote.Heard{Message: remote.Message{Type: "connected"}})
	heard(remote.Heard{Message: remote.Message{Type: "rows", Rows: map[string]json.RawMessage{"automations": json.RawMessage(`[{"name":"brief","enabled":true},{"name":"digest"}]`)}}})
	s := heard(remote.Heard{Message: remote.Message{Type: "status", Status: &runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthError, Idling: true}, ProblemsBelow: []runstatus.Reason{broke, trust},
			Below: []string{"automation:brief", "automation:digest", "backend"}},
		{Key: "automation:brief", Name: "brief", Status: runstatus.NodeStatus{Health: runstatus.HealthError, Idling: true}, Below: []string{"plugin:gmail"},
			Target: runstatus.Target{Action: "show-run", Hook: "brief"}},
		{Key: "plugin:gmail", Name: "gmail", Status: runstatus.NodeStatus{Health: runstatus.HealthError, Idling: true}, Problems: []runstatus.Reason{broke},
			Target: runstatus.Target{Action: "show-app"}},
		{Key: "automation:digest", Name: "digest", Status: runstatus.NodeStatus{Health: runstatus.HealthError, Idling: true}, Problems: []runstatus.Reason{trust, slow},
			Target: runstatus.Target{Action: "show-run", Hook: "digest"}},
		{Key: "backend", Name: "backend", Status: runstatus.NodeStatus{Health: runstatus.HealthOK, Idling: true}, Problems: []runstatus.Reason{unread},
			Target: runstatus.Target{Action: "show-updates"}},
	}}}})
	r := node(s, "remote:homelab")
	if r == nil || len(r.Problems) != 0 || !slices.Equal(r.Below, []string{"automation:homelab:brief", "automation:homelab:digest", "homelab:backend"}) || r.Status.Health != runstatus.HealthError {
		t.Fatalf("the remote, with its core's tree below it and nothing of its own: %+v", r)
	}
	var below []string
	for _, why := range r.ProblemsBelow {
		below = append(below, why.Node+" "+why.Text)
	}
	if !slices.Equal(below, []string{"plugin:homelab:gmail homelab: gmail can't be reached", "automation:homelab:digest homelab: digest isn't trusted"}) {
		t.Fatalf("what reaches it is what reached its core's head, each on its node: %q", below)
	}
	if d := node(s, "automation:homelab:digest"); d == nil || len(d.Problems) != 2 || d.Status.Health != runstatus.HealthError || d.Name != "homelab:digest" ||
		d.Target.Hook != "homelab:digest" || !d.Problems[0].Quiet {
		t.Fatalf("a paused automation of theirs, with its own problems as they were judged: %+v", d)
	}
	if n := node(s, "homelab:backend"); n == nil || n.Status.Health != runstatus.HealthOK {
		t.Fatalf("a node of theirs with no kind: %+v", n)
	}
	inHomelab := runstatus.Target{Action: "show-remotes", Remote: "homelab"}
	for _, key := range []string{"plugin:homelab:gmail", "homelab:backend"} {
		if n := node(s, key); n.Target != inHomelab || len(n.Problems) != 1 || n.Problems[0].Target != inHomelab {
			t.Errorf("%s opens a page about this app, not the remote: %+v", key, n)
		}
	}
	s = heard(remote.Heard{Message: remote.Message{Type: "status", Status: daemonDown()}})
	if r := node(s, "remote:homelab"); s.Head().Status.Health != runstatus.HealthError || r.Status.Health != runstatus.HealthError || len(r.Below) != 0 ||
		len(r.Problems) != 1 || !strings.HasPrefix(r.Problems[0].Text, "homelab: the daemon isn't running") || !slices.Contains(s.Reaching(), r.Problems[0]) {
		t.Fatalf("a remote whose daemon is down, its serve still answering: the app %s, the remote %+v", s.Head().Status.Health, r)
	}
	s = heard(remote.Heard{Message: remote.Message{Type: "unreachable"}, Problem: "timed out"})
	if r := node(s, "remote:homelab"); len(r.Below) != 0 || len(r.Problems) != 1 || node(s, "plugin:homelab:gmail") != nil {
		t.Fatalf("a remote that can't be reached has nothing below it: %+v", r)
	}
}
